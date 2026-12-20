import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { mkdtempDisposableSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { test } from "node:test";

import { isMap, isSeq, parseDocument } from "yaml";

const workflow = parseDocument(
  readFileSync(
    new URL("../.github/workflows/release-from-tag.yml", import.meta.url),
    "utf-8"
  )
);
const cli = (refType: string, refName: string) => {
  const steps = workflow.getIn(["jobs", "resolve-target", "steps"]);
  assert.ok(isSeq(steps));
  const resolve = steps.items.find(
    (step) => isMap(step) && step.get("id") === "resolve"
  );
  assert.ok(isMap(resolve));
  const run = resolve.get("run");
  assert.ok(typeof run === "string");
  using directory = mkdtempDisposableSync(path.join(tmpdir(), "release-ref-"));
  const output = path.join(directory.path, "output");
  writeFileSync(output, "");
  writeFileSync(
    path.join(directory.path, "go"),
    `#!/bin/sh
set -eu
case "$*" in
  'tool task manifest -- get-target-from-tag nginx-1.30.7'|'tool task manifest -- get-target-from-tag nginx-1.30.7-test/revision') echo nginx ;;
  'tool task manifest -- get-official-version nginx') echo 1.30.7 ;;
  *) exit 1 ;;
esac
`,
    { mode: 0o700 }
  );
  const result = spawnSync("bash", ["-e", "-c", run], {
    encoding: "utf-8",
    env: {
      ...process.env,
      GITHUB_OUTPUT: output,
      GITHUB_REF_NAME: refName,
      GITHUB_REF_TYPE: refType,
      PATH: [directory.path, process.env.PATH].join(path.delimiter)
    }
  });
  assert.ifError(result.error);
  return { output: readFileSync(output, "utf-8"), status: result.status };
};

await test("dispatch resolves the selected release tag", () => {
  assert.ok(workflow.hasIn(["on", "workflow_dispatch"]));
  assert.deepEqual(cli("tag", "nginx-1.30.7"), {
    output: "target=nginx\nversion=1.30.7\n",
    status: 0
  });
});

await test("dispatch rejects a branch named like a release tag", () => {
  assert.deepEqual(cli("branch", "nginx-1.30.7"), { output: "", status: 1 });
});

await test("dispatch rejects a tag with a slash in the archive name", () => {
  assert.deepEqual(cli("tag", "nginx-1.30.7-test/revision"), {
    output: "",
    status: 1
  });
});
