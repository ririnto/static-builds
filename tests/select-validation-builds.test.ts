import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdirSync, mkdtempDisposableSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { test } from "node:test";
import { fileURLToPath } from "node:url";

const selectValidationBuilds = (changedFile: string) => {
  using directory = mkdtempDisposableSync(path.join(tmpdir(), "validation-"));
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
  writeFileSync(path.join(cwd, "metadata.json"), '{"nginx":{},"vector":{}}');
  const file = path.join(cwd, changedFile);
  mkdirSync(path.dirname(file), { recursive: true });
  writeFileSync(file, "before\n");
  git("add", ".");
  commit("Baseline");
  writeFileSync(file, "after\n");
  git("add", changedFile);
  commit("Change build input");
  const script = fileURLToPath(
    new URL("../.github/scripts/select-validation-builds.ts", import.meta.url)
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

await test("a Compose-only change validates both libc variants without enabling Vector arm64", () => {
  assert.deepEqual(selectValidationBuilds("compose.yaml"), {
    glibc: allBuilds,
    musl: allBuilds
  });
});

await test("a glibc validation workflow change selects every glibc target", () => {
  assert.deepEqual(
    selectValidationBuilds(".github/workflows/validate-glibc.yml"),
    {
      glibc: allBuilds,
      musl: noBuilds
    }
  );
});

await test("a musl validation workflow change selects every musl target", () => {
  assert.deepEqual(
    selectValidationBuilds(".github/workflows/validate-builds.yml"),
    {
      glibc: noBuilds,
      musl: allBuilds
    }
  );
});

await test("a glibc Dockerfile change validates only its glibc target", () => {
  assert.deepEqual(selectValidationBuilds("nginx/glibc.Dockerfile"), {
    glibc: nginxBuilds,
    musl: noBuilds
  });
});

await test("a musl Dockerfile change validates only its musl target", () => {
  assert.deepEqual(selectValidationBuilds("nginx/musl.Dockerfile"), {
    glibc: noBuilds,
    musl: nginxBuilds
  });
});

await test("a target README change skips both libc variants", () => {
  assert.deepEqual(selectValidationBuilds("nginx/README.md"), {
    glibc: noBuilds,
    musl: noBuilds
  });
});
