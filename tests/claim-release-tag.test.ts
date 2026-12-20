import assert from "node:assert/strict";
import { execFileSync, spawnSync } from "node:child_process";
import { mkdtempDisposableSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { test } from "node:test";
import { fileURLToPath } from "node:url";

const script = fileURLToPath(
  new URL("../.github/scripts/claim-release-tag.sh", import.meta.url)
);
const tag = "nginx-1.30.7";
const ref = `refs/tags/${tag}`;
const gitLocalVariables = new Set(
  execFileSync("git", ["rev-parse", "--local-env-vars"], {
    encoding: "utf-8"
  })
    .trim()
    .split("\n")
);
const fixtureEnv = Object.fromEntries(
  Object.entries(process.env).filter(([name]) => !gitLocalVariables.has(name))
);
const git = (repository: string, ...arguments_: string[]) =>
  execFileSync("git", ["-C", repository, ...arguments_], {
    encoding: "utf-8",
    env: fixtureEnv
  }).trim();

const fixture = (directory: string) => {
  const remote = path.join(directory, "remote.git");
  const work = path.join(directory, "work");
  const output = path.join(directory, "output");
  git(directory, "init", "--quiet", "--bare", remote);
  git(directory, "init", "--quiet", work);
  git(work, "config", "user.email", "release@example.invalid");
  git(work, "config", "user.name", "Release Test");
  git(work, "remote", "add", "origin", remote);
  git(work, "commit", "--quiet", "--allow-empty", "-m", "Prior");
  const prior = git(work, "rev-parse", "HEAD");
  git(work, "commit", "--quiet", "--allow-empty", "-m", "Build");
  const commit = git(work, "rev-parse", "HEAD");
  git(work, "push", "--quiet", "origin", "HEAD:refs/heads/main");
  writeFileSync(
    path.join(directory, "gh"),
    `#!/bin/sh
set -eu
test "$1" = api
shift
while [ "$#" -gt 0 ]; do
  case "$1" in
    --method) method=$2; shift ;;
    --raw-field)
      case "$2" in
        ref=*) ref=\${2#ref=} ;;
        sha=*) sha=\${2#sha=} ;;
        *) exit 1 ;;
      esac
      shift
      ;;
    repos/example/repository/git/refs) endpoint=$1 ;;
    --silent) ;;
    *) exit 1 ;;
  esac
  shift
done
test "\${method:-}" = POST
test -n "\${endpoint:-}"
test "\${FAIL_CREATE:-}" != 'true'
git --git-dir="$REMOTE" update-ref "$ref" "$sha" ''
`,
    { mode: 0o700 }
  );
  return {
    breakRemote: () =>
      git(
        work,
        "remote",
        "set-url",
        "origin",
        path.join(directory, "missing.git")
      ),
    claim: (mode: string, failCreate = false) => {
      writeFileSync(output, "");
      const result = spawnSync("bash", [script, mode, tag], {
        cwd: work,
        encoding: "utf-8",
        env: {
          ...fixtureEnv,
          FAIL_CREATE: String(failCreate),
          GITHUB_OUTPUT: output,
          GITHUB_REPOSITORY: "example/repository",
          PATH: [directory, process.env.PATH].join(path.delimiter),
          REMOTE: remote
        }
      });
      assert.ifError(result.error);
      return {
        output: readFileSync(output, "utf-8"),
        status: result.status
      };
    },
    commit,
    publishTag: (...arguments_: string[]) => {
      git(work, "tag", ...arguments_);
      git(work, "push", "--quiet", "origin", ref);
    },
    remoteTag: () => git(remote, "for-each-ref", "--format=%(objectname)", ref),
    setRemoteTag: (name: string, sha: string) =>
      git(remote, "update-ref", `refs/tags/${name}`, sha),
    prior
  };
};

await test("claims an unused canonical tag at the release commit", () => {
  using directory = mkdtempDisposableSync(path.join(tmpdir(), "claim-tag-"));
  const { claim, commit, remoteTag } = fixture(directory.path);
  assert.deepEqual(claim("automatic"), { output: "publish=true\n", status: 0 });
  assert.equal(remoteTag(), commit);
});

await test("an existing tag can recover the same release after the claim", () => {
  using directory = mkdtempDisposableSync(path.join(tmpdir(), "claim-tag-"));
  const { claim, commit, remoteTag } = fixture(directory.path);
  assert.deepEqual(claim("automatic"), { output: "publish=true\n", status: 0 });
  assert.deepEqual(claim("existing", true), {
    output: "publish=true\n",
    status: 0
  });
  assert.equal(remoteTag(), commit);
});

await test("skips if another publisher claimed the canonical tag", () => {
  using directory = mkdtempDisposableSync(path.join(tmpdir(), "claim-tag-"));
  const { claim, prior, publishTag, remoteTag } = fixture(directory.path);
  publishTag(tag, prior);
  assert.deepEqual(claim("automatic"), {
    output: "publish=false\n",
    status: 0
  });
  assert.equal(remoteTag(), prior);
});

await test("fails when claiming a missing tag fails", () => {
  using directory = mkdtempDisposableSync(path.join(tmpdir(), "claim-tag-"));
  const { claim, remoteTag } = fixture(directory.path);
  assert.deepEqual(claim("automatic", true), { output: "", status: 1 });
  assert.equal(remoteTag(), "");
});

await test("fails when only a nested suffix matches the canonical ref", () => {
  using directory = mkdtempDisposableSync(path.join(tmpdir(), "claim-tag-"));
  const { claim, commit, remoteTag, setRemoteTag } = fixture(directory.path);
  setRemoteTag(`other/${ref}`, commit);
  assert.deepEqual(claim("automatic", true), { output: "", status: 1 });
  assert.equal(remoteTag(), "");
});

await test("fails when the remote cannot list tags after a failed claim", () => {
  using directory = mkdtempDisposableSync(path.join(tmpdir(), "claim-tag-"));
  const { breakRemote, claim } = fixture(directory.path);
  breakRemote();
  assert.deepEqual(claim("automatic", true), { output: "", status: 1 });
});

await test("verifies an annotated tag by its commit", () => {
  using directory = mkdtempDisposableSync(path.join(tmpdir(), "claim-tag-"));
  const { claim, commit, publishTag } = fixture(directory.path);
  publishTag("-a", "-m", "Release", tag, commit);
  assert.deepEqual(claim("existing"), { output: "publish=true\n", status: 0 });
});

await test("rejects missing and moved tags", () => {
  using directory = mkdtempDisposableSync(path.join(tmpdir(), "claim-tag-"));
  const { claim, prior, publishTag } = fixture(directory.path);
  assert.deepEqual(claim("existing"), { output: "", status: 1 });
  publishTag(tag, prior);
  assert.deepEqual(claim("existing"), { output: "", status: 1 });
});
