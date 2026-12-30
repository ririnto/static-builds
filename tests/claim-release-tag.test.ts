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
      if (failCreate) {
        writeFileSync(
          path.join(remote, "hooks", "pre-receive"),
          "#!/bin/sh\nexit 1\n",
          {
            mode: 0o700
          }
        );
      }
      const result = spawnSync("bash", [script, mode, tag], {
        cwd: work,
        encoding: "utf-8",
        env: {
          ...fixtureEnv,
          GITHUB_OUTPUT: output,
          GIT_COMMITTER_DATE: "2026-01-01T00:00:00Z"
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
      git(work, "tag", "-d", tag);
    },
    removeLocalTag: () => git(work, "tag", "-d", tag),
    remoteCommit: () => git(remote, "rev-parse", `${ref}^{commit}`),
    remoteTagType: () => git(remote, "cat-file", "-t", ref),
    remoteTagMessage: () =>
      git(remote, "for-each-ref", "--format=%(contents:subject)", ref),
    remoteTag: () => git(remote, "for-each-ref", "--format=%(objectname)", ref),
    setRemoteTag: (name: string, sha: string) =>
      git(remote, "update-ref", `refs/tags/${name}`, sha),
    prior
  };
};

await test("claims an unused canonical tag at the release commit", () => {
  using directory = mkdtempDisposableSync(path.join(tmpdir(), "claim-tag-"));
  const { claim, commit, remoteCommit, remoteTagType, remoteTagMessage } =
    fixture(directory.path);
  assert.deepEqual(claim("automatic"), { output: "publish=true\n", status: 0 });
  assert.equal(remoteTagType(), "tag");
  assert.equal(remoteCommit(), commit);
  assert.ok(remoteTagMessage().length > 0);
});

await test("an existing tag can recover the same release after the claim", () => {
  using directory = mkdtempDisposableSync(path.join(tmpdir(), "claim-tag-"));
  const { claim, commit, remoteCommit, remoteTag } = fixture(directory.path);
  assert.deepEqual(claim("automatic"), { output: "publish=true\n", status: 0 });
  const claimed = remoteTag();
  assert.deepEqual(claim("existing"), {
    output: "publish=true\n",
    status: 0
  });
  assert.equal(remoteCommit(), commit);
  assert.equal(remoteTag(), claimed);
});

await test("resumes only a previously claimed tag at the original build commit", () => {
  using directory = mkdtempDisposableSync(path.join(tmpdir(), "claim-tag-"));
  const { claim, commit, remoteTag, remoteCommit, publishTag } = fixture(
    directory.path
  );
  assert.deepEqual(claim("resume"), { output: "publish=false\n", status: 0 });
  publishTag("-a", "-m", "Original release", tag, commit);
  const claimed = remoteTag();
  assert.deepEqual(claim("resume"), { output: "publish=true\n", status: 0 });
  assert.equal(remoteTag(), claimed);
  assert.equal(remoteCommit(), commit);
  using other = mkdtempDisposableSync(path.join(tmpdir(), "claim-tag-"));
  const different = fixture(other.path);
  different.publishTag(tag, different.prior);
  assert.deepEqual(different.claim("resume"), {
    output: "publish=false\n",
    status: 0
  });
  assert.equal(different.remoteCommit(), different.prior);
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

await test("skips an identical tag claimed by another publisher", () => {
  using directory = mkdtempDisposableSync(path.join(tmpdir(), "claim-tag-"));
  const { claim, remoteTag, removeLocalTag } = fixture(directory.path);
  assert.deepEqual(claim("automatic"), { output: "publish=true\n", status: 0 });
  const claimed = remoteTag();
  removeLocalTag();
  assert.deepEqual(claim("automatic"), {
    output: "publish=false\n",
    status: 0
  });
  assert.equal(remoteTag(), claimed);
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

await test("checks an annotated tag by its commit", () => {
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
