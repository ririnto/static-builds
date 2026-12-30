import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdirSync, mkdtempDisposableSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { test } from "node:test";
import { fileURLToPath } from "node:url";

import metadata from "../metadata.json" with { type: "json" };

const selectBuildChecks = (
  changedFile: string,
  before = "before\n",
  after = "after\n"
) => {
  using directory = mkdtempDisposableSync(path.join(tmpdir(), "build-checks-"));
  const cwd = directory.path;
  const gitLocalVariables = execFileSync(
    "git",
    ["rev-parse", "--local-env-vars"],
    {
      encoding: "utf-8"
    }
  );
  const localNames = new Set(gitLocalVariables.trim().split("\n"));
  const env = Object.fromEntries(
    Object.entries(process.env).filter(([name]) => !localNames.has(name))
  );
  const git = (...args: string[]) =>
    execFileSync("git", args, { cwd, encoding: "utf-8", env });
  const commit = (name: string) =>
    git(
      "-c",
      "user.name=Test",
      "-c",
      "user.email=test@example.com",
      "commit",
      "-qm",
      name
    );
  git("init", "-q");
  if (changedFile !== "metadata.json") {
    writeFileSync(path.join(cwd, "metadata.json"), '{"nginx":{},"vector":{}}');
  }
  const file = path.join(cwd, changedFile);
  mkdirSync(path.dirname(file), { recursive: true });
  writeFileSync(file, before);
  git("add", ".");
  commit("Baseline");
  writeFileSync(file, after);
  git("add", changedFile);
  commit("Change build input");
  const script = fileURLToPath(
    new URL("../.github/scripts/select-build-checks.ts", import.meta.url)
  );
  const select = (variant: "glibc" | "musl") =>
    JSON.parse(
      execFileSync(process.execPath, [script, variant, "pull_request"], {
        cwd,
        encoding: "utf-8",
        env
      })
    ) as unknown;
  return { glibc: select("glibc"), musl: select("musl") };
};

const noBuilds = { include: [] };
const nginxBuilds = {
  include: [
    { arch: "amd64", target: "nginx" },
    { arch: "arm64", target: "nginx" }
  ]
};
const allBuilds = {
  include: [...nginxBuilds.include, { arch: "amd64", target: "vector" }]
};

await test("a Compose-only change selects both libc variants and omits Vector arm64", () => {
  assert.deepEqual(selectBuildChecks("compose.yaml"), {
    glibc: allBuilds,
    musl: allBuilds
  });
});

await test("a glibc build check workflow change selects every glibc target", () => {
  assert.deepEqual(selectBuildChecks(".github/workflows/check-glibc.yml"), {
    glibc: allBuilds,
    musl: noBuilds
  });
});

await test("a musl build check workflow change selects every musl target", () => {
  assert.deepEqual(selectBuildChecks(".github/workflows/check-builds.yml"), {
    glibc: noBuilds,
    musl: allBuilds
  });
});

await test("a glibc Dockerfile change selects only its glibc target", () => {
  assert.deepEqual(selectBuildChecks("nginx/glibc.Dockerfile"), {
    glibc: nginxBuilds,
    musl: noBuilds
  });
});

await test("a musl Dockerfile change selects only its musl target", () => {
  assert.deepEqual(selectBuildChecks("nginx/musl.Dockerfile"), {
    glibc: noBuilds,
    musl: nginxBuilds
  });
});

await test("a shared QuickJS pin change selects both Nginx targets for both libc variants", () => {
  const before = structuredClone(metadata);
  const after = structuredClone(metadata);
  for (const target of ["nginx", "nginx-upstream-healthcheck"] as const) {
    before[target].env.QUICKJS_VERSION = "0.18.0";
    after[target].env.QUICKJS_VERSION = "0.19.0";
  }
  const builds = {
    include: [
      ...nginxBuilds.include,
      { arch: "amd64", target: "nginx-upstream-healthcheck" },
      { arch: "arm64", target: "nginx-upstream-healthcheck" }
    ]
  };
  assert.deepEqual(
    selectBuildChecks(
      "metadata.json",
      JSON.stringify(before),
      JSON.stringify(after)
    ),
    { glibc: builds, musl: builds }
  );
});

await test("a target README change skips both libc variants", () => {
  assert.deepEqual(selectBuildChecks("nginx/README.md"), {
    glibc: noBuilds,
    musl: noBuilds
  });
});

await test("a Go contributor test change does not build release artifacts", () => {
  assert.deepEqual(selectBuildChecks("internal/metadata/parser_test.go"), {
    glibc: noBuilds,
    musl: noBuilds
  });
  assert.deepEqual(selectBuildChecks("cmd/download/main_test.go"), {
    glibc: noBuilds,
    musl: noBuilds
  });
});

await test("a production Go helper change still selects all release artifacts", () => {
  assert.deepEqual(selectBuildChecks("internal/metadata/parser.go"), {
    glibc: allBuilds,
    musl: allBuilds
  });
  assert.deepEqual(selectBuildChecks("cmd/download/main.go"), {
    glibc: allBuilds,
    musl: allBuilds
  });
});
