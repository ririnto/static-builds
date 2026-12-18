import assert from "node:assert/strict";
import { execFileSync, spawnSync } from "node:child_process";
import { mkdirSync, mkdtempDisposableSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { test } from "node:test";
import { fileURLToPath } from "node:url";

const script = fileURLToPath(
  new URL("../.github/scripts/select-validation-builds.ts", import.meta.url)
);
const repository = () => {
  const directory = mkdtempDisposableSync(
    path.join(tmpdir(), "validation-builds-")
  );
  const git = (...arguments_: string[]) =>
    execFileSync(
      "git",
      [
        "-c",
        "user.name=Build Validation",
        "-c",
        "user.email=validation@example.com",
        "-c",
        "commit.gpgSign=false",
        ...arguments_
      ],
      { cwd: directory.path, encoding: "utf-8" }
    );
  const write = (file: string, contents: string) => {
    const destination = path.join(directory.path, file);
    mkdirSync(path.dirname(destination), { recursive: true });
    writeFileSync(destination, contents);
  };
  const commit = (message: string) => {
    git("add", ".");
    git("commit", "-qm", message);
  };
  const run = (variant: string, event = "pull_request") =>
    spawnSync(process.execPath, [script, variant, event], {
      cwd: directory.path,
      encoding: "utf-8"
    });
  const select = (variant: string, event?: string): unknown => {
    const result = run(variant, event);
    assert.ifError(result.error);
    assert.equal(result.status, 0, result.stderr);
    return JSON.parse(result.stdout) as unknown;
  };
  git("init", "-q", "-b", "main");
  write(
    "metadata.json",
    JSON.stringify({
      vector: { env: { VERSION: "1.0" } },
      nginx: { env: { VERSION: "1.1", MODULE: "2.0" } },
      haproxy: { env: { VERSION: "3.1" } }
    })
  );
  write("nginx/shared.c", "original source");
  commit("Initial manifest");
  return {
    commit,
    git,
    run,
    select,
    write,
    [Symbol.dispose]() {
      directory.remove();
    }
  };
};

const bothArchitectures = (target: string) => [
  { arch: "amd64", target },
  { arch: "arm64", target }
];
const allBuilds = {
  include: [
    ...bothArchitectures("haproxy"),
    ...bothArchitectures("nginx"),
    { arch: "amd64", target: "vector" }
  ]
};

await test("selects only changes introduced by the pull request merge", () => {
  using repo = repository();
  repo.git("switch", "-qc", "topic");
  repo.write("haproxy/glibc.Dockerfile", "glibc-only change");
  repo.commit("Change HAProxy");
  repo.write("vector/musl.Dockerfile", "musl-only change");
  repo.commit("Change Vector");
  repo.git("switch", "-q", "main");
  repo.write("nginx/shared.c", "base-only change");
  repo.commit("Change nginx on main");
  repo.git("merge", "-q", "--no-ff", "topic", "-m", "Merge pull request");
  assert.deepEqual(repo.select("glibc"), {
    include: bothArchitectures("haproxy")
  });
  assert.deepEqual(repo.select("musl"), {
    include: [{ arch: "amd64", target: "vector" }]
  });
});

await test("selects new and changed manifest entries and omits removed targets", () => {
  using repo = repository();
  repo.git("rm", "-q", "nginx/shared.c");
  repo.write(
    "metadata.json",
    JSON.stringify({
      added: { env: { VERSION: "2.0" } },
      haproxy: { env: { VERSION: "3.2" } },
      vector: { env: { VERSION: "1.0" } }
    })
  );
  repo.commit("Add, update and remove targets");
  for (const variant of ["musl", "glibc"]) {
    assert.deepEqual(repo.select(variant), {
      include: [...bothArchitectures("added"), ...bothArchitectures("haproxy")]
    });
  }
});

await test("skips docs, validation orchestration, and semantic no-op manifest edits", () => {
  using repo = repository();
  repo.write("README.md", "documentation");
  repo.write("nginx/README.md", "target documentation");
  repo.write("internal/README.md", "shared documentation");
  repo.write(".github/workflows/validate-builds.yml", "validation workflow");
  repo.write(
    "metadata.json",
    JSON.stringify({
      nginx: { env: { MODULE: "2.0", VERSION: "1.1" } },
      haproxy: { env: { VERSION: "3.1" } },
      vector: { env: { VERSION: "1.0" } }
    })
  );
  repo.commit("Edit documentation and reorder manifest keys");
  for (const variant of ["musl", "glibc"]) {
    assert.deepEqual(repo.select(variant), { include: [] });
  }
});

await test("selects only the owner of a shared module input", () => {
  using repo = repository();
  repo.write("haproxy/config/file\nname", "module input");
  repo.commit("Add target input");
  for (const variant of ["musl", "glibc"]) {
    assert.deepEqual(repo.select(variant), {
      include: bothArchitectures("haproxy")
    });
  }
});

await test("fans out on common inputs and limits packaging changes to musl", () => {
  using repo = repository();
  repo.write(".github/actions/setup-buildkit/action.yml", "shared action");
  repo.commit("Change a shared action");
  for (const variant of ["musl", "glibc"]) {
    assert.deepEqual(repo.select(variant), allBuilds);
  }
  repo.write(".goreleaser.yaml", "packaging change");
  repo.commit("Change musl packaging");
  assert.deepEqual(repo.select("musl"), allBuilds);
  assert.deepEqual(repo.select("glibc"), { include: [] });
});

await test("dispatch selects every target without requiring a base commit", () => {
  using repo = repository();
  assert.deepEqual(repo.select("glibc", "workflow_dispatch"), allBuilds);
  const pullRequest = repo.run("glibc");
  assert.equal(pullRequest.status, 1);
  assert.equal(pullRequest.stdout, "");
});

await test("fails without a matrix when the checked-out manifest is invalid", () => {
  using repo = repository();
  repo.write("metadata.json", "{");
  repo.commit("Invalid manifest");
  const result = repo.run("glibc");
  assert.equal(result.status, 1);
  assert.equal(result.stdout, "");
});
