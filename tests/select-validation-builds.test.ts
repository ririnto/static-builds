import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdtempDisposableSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { test } from "node:test";
import { fileURLToPath } from "node:url";

await test("a Compose-only change validates both libc variants without enabling Vector arm64", () => {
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
  writeFileSync(path.join(cwd, "compose.yaml"), "services: {}\n");
  git("add", ".");
  commit("Baseline");
  writeFileSync(path.join(cwd, "compose.yaml"), "services: {} # changed\n");
  git("add", "compose.yaml");
  commit("Compose change");
  const script = fileURLToPath(
    new URL("../.github/scripts/select-validation-builds.ts", import.meta.url)
  );
  for (const variant of ["glibc", "musl"]) {
    const result = execFileSync(
      process.execPath,
      [script, variant, "pull_request"],
      {
        cwd,
        encoding: "utf-8",
        env
      }
    );
    assert.deepEqual(JSON.parse(result), {
      include: [
        { arch: "amd64", target: "nginx" },
        { arch: "arm64", target: "nginx" },
        { arch: "amd64", target: "vector" }
      ]
    });
  }
});
