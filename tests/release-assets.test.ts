import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import {
  existsSync,
  mkdirSync,
  mkdtempDisposableSync,
  readFileSync,
  readdirSync,
  unlinkSync,
  writeFileSync
} from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { test } from "node:test";
import { fileURLToPath } from "node:url";

const script = fileURLToPath(
  new URL("../.github/scripts/release-assets.sh", import.meta.url)
);
const version = "1.2.3";
const tag = `test-${version}`;
const digest = (bytes: Buffer) =>
  createHash("sha256").update(bytes).digest("hex");
const fixture = (directory: string) => {
  const remote = path.join(directory, "remote");
  const bin = path.join(directory, "bin");
  const archive = path.join(directory, tag);
  mkdirSync(bin);
  for (const [suffix, payload] of [
    [".tgz", Buffer.from("glibc payload")],
    ["-musl.tgz", Buffer.from("musl payload")]
  ] as const) {
    writeFileSync(archive + suffix, payload);
    writeFileSync(`${archive}${suffix}.sha256`, digest(payload));
  }
  writeFileSync(
    path.join(bin, "gh"),
    `#!/usr/bin/env node
import { createHash } from "node:crypto";
import { copyFileSync, constants, existsSync, mkdirSync, readFileSync, readdirSync, writeFileSync } from "node:fs";
import path from "node:path";
const [op, command, tag, ...args] = process.argv.slice(2);
const remote = process.env.TEST_RELEASE_REMOTE;
if (process.env.TEST_RELEASE_UNAVAILABLE) {
  console.log(JSON.stringify({status:"503",message:"Unavailable"}));
  process.exit(1);
}
if (op === "api") {
  if (!existsSync(remote)) {
    console.log(JSON.stringify({ status: "404", message: "Not Found" }));
    process.exit(1);
  }
  console.log(JSON.stringify({
    tag_name: command.split("/").at(-1), draft:false, prerelease:false, body:"<!-- static-builds:dual-libc-v1 -->",
    assets: readdirSync(remote).map(name => ({name, state:"uploaded",
      digest:"sha256:" + createHash("sha256").update(readFileSync(path.join(remote,name))).digest("hex")}))
  }));
} else if (op === "release" && command === "create") {
  mkdirSync(remote);
} else if (op === "release" && command === "upload") {
  for (const file of args.slice(2)) {
    copyFileSync(file,path.join(remote,path.basename(file)),constants.COPYFILE_EXCL);
  }
} else if (op === "release" && command === "download") {
  const name = args[args.indexOf("--pattern") + 1];
  const dest = args[args.indexOf("--output") + 1];
  if (process.env.TEST_RELEASE_CORRUPT === name) writeFileSync(dest,"different bytes");
  else copyFileSync(path.join(remote,name),dest,constants.COPYFILE_EXCL);
} else process.exit(2);
`,
    { mode: 0o700 }
  );
  const invoke = (mode: string, env: NodeJS.ProcessEnv = {}) => {
    const result = spawnSync("bash", [script, mode, archive, version], {
      encoding: "utf-8",
      env: {
        ...process.env,
        PATH: [bin, path.dirname(process.execPath), process.env.PATH].join(
          path.delimiter
        ),
        TAG: tag,
        GITHUB_REPOSITORY: "fixture/repo",
        TEST_RELEASE_REMOTE: remote,
        ...env
      }
    });
    assert.ifError(result.error);
    return result;
  };
  return { invoke, remote, archive };
};

await test("checks public assets without writing, then creates and resumes only missing bytes", () => {
  using directory = mkdtempDisposableSync(
    path.join(tmpdir(), "release-assets-")
  );
  const { invoke, remote, archive } = fixture(directory.path);
  assert.notEqual(invoke("check").status, 0);
  assert.equal(existsSync(remote), false);
  const created = invoke("publish");
  assert.equal(created.status, 0, created.stdout + created.stderr);
  assert.equal(readdirSync(remote).length, 4);
  const checked = invoke("check");
  assert.equal(checked.status, 0, checked.stdout + checked.stderr);
  const repeated = invoke("publish");
  assert.equal(repeated.status, 0, repeated.stdout + repeated.stderr);
  unlinkSync(path.join(remote, `${version}-musl.tgz`));
  assert.notEqual(invoke("check").status, 0);
  const resumed = invoke("publish");
  assert.equal(resumed.status, 0, resumed.stdout + resumed.stderr);
  assert.deepEqual(
    readFileSync(path.join(remote, `${version}-musl.tgz`)),
    readFileSync(`${archive}-musl.tgz`)
  );
  assert.equal(invoke("check").status, 0);
});

await test("conflicting present assets block missing uploads and corrupted download blocks check", () => {
  using directory = mkdtempDisposableSync(
    path.join(tmpdir(), "release-assets-")
  );
  const { invoke, remote } = fixture(directory.path);
  assert.equal(invoke("publish").status, 0);
  assert.notEqual(
    invoke("check", { TEST_RELEASE_CORRUPT: `${version}.tgz` }).status,
    0
  );
  writeFileSync(path.join(remote, `${version}.tgz`), "foreign payload");
  unlinkSync(path.join(remote, `${version}-musl.tgz`));
  assert.notEqual(invoke("publish").status, 0);
  assert.equal(existsSync(path.join(remote, `${version}-musl.tgz`)), false);
  assert.equal(
    readFileSync(path.join(remote, `${version}.tgz`), "utf-8"),
    "foreign payload"
  );
});

await test("an unavailable registry never creates a release", () => {
  using directory = mkdtempDisposableSync(
    path.join(tmpdir(), "release-assets-")
  );
  const { invoke, remote } = fixture(directory.path);
  assert.notEqual(
    invoke("publish", { TEST_RELEASE_UNAVAILABLE: "true" }).status,
    0
  );
  assert.equal(existsSync(remote), false);
});
