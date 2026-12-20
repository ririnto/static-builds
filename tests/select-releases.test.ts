import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import {
  copyFileSync,
  mkdirSync,
  mkdtempDisposableSync,
  writeFileSync
} from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { test } from "node:test";

const entries = {
  dnsmasq: { tag_prefix: "dnsmasq", version: "2.93" },
  nginx: { tag_prefix: "nginx", version: "1.30.7" },
  "nginx-upstream-healthcheck": {
    tag_prefix: "nginx-upstream-healthcheck",
    version: "1.30.7"
  },
  "node-exporter": { tag_prefix: "node-exporter", version: "1.13.1" }
};
const cli = (input: string, ...arguments_: string[]) => {
  using directory = mkdtempDisposableSync(path.join(tmpdir(), "release-"));
  const script = path.join(
    directory.path,
    ".github/scripts/select-releases.ts"
  );
  mkdirSync(path.dirname(script), { recursive: true });
  copyFileSync(
    new URL("../.github/scripts/select-releases.ts", import.meta.url),
    script
  );
  writeFileSync(
    path.join(directory.path, "metadata.json"),
    JSON.stringify(
      Object.fromEntries(
        Object.entries(entries).map(([target, entry]) => [
          target,
          {
            env: { VERSION: entry.version },
            tag_prefix: entry.tag_prefix,
            version_env_var: "VERSION"
          }
        ])
      )
    )
  );
  const refs = path.join(directory.path, "tag-refs");
  writeFileSync(refs, input);
  return spawnSync(process.execPath, [script, refs, ...arguments_], {
    encoding: "utf-8"
  });
};

const tagRef = (tag: string) => `${"a".repeat(40)}\trefs/tags/${tag}\n`;

const candidate = (target: keyof typeof entries) => {
  const { tag_prefix: prefix, version } = entries[target];
  return { tag: `${prefix}-${version}`, target, version };
};

const select = (tags: string[], ...arguments_: string[]) => {
  const result = cli(tags.map(tagRef).join(""), ...arguments_);
  assert.ifError(result.error);
  assert.equal(result.status, 0, result.stderr);
  return JSON.parse(result.stdout) as unknown;
};

await test("selects every manifest target when there are no remote tags", () => {
  assert.deepEqual(select([]), {
    include: [
      candidate("dnsmasq"),
      candidate("nginx"),
      candidate("nginx-upstream-healthcheck"),
      candidate("node-exporter")
    ]
  });
});

await test("matches historical revisions and isolates overlapping nginx prefixes", () => {
  assert.deepEqual(
    select([
      "nginx-resty-upstream-healthcheck-1.30.7.12",
      "dnsmasq-2.93.3",
      "nginx-1.30.70-1",
      "nginx-1.30.7.1-1"
    ]),
    { include: [candidate("nginx"), candidate("node-exporter")] }
  );
});

await test("a remote tag alone excludes its upstream version", () => {
  const canonical = "node-exporter-1.13.1";
  const historical = `${canonical}-main-${"a".repeat(40)}`;
  for (const tag of [
    canonical,
    historical,
    `${canonical}-libc-1`,
    `${canonical}-test/revision`
  ]) {
    assert.deepEqual(select([tag], "node-exporter"), { include: [] });
  }
});

await test("keeps a target eligible when only other prefixes and versions have tags", () => {
  assert.deepEqual(
    select(
      [
        "nginx-upstream-healthcheck-1.30.7",
        "nginx-1.30.6",
        "nginx-1.30.70",
        "nginx-1.30.7.1-1",
        "nginx-1.30.7.post",
        "nginx-1.30.7-",
        "experimental/nginx-1.30.7"
      ],
      "nginx"
    ),
    { include: [candidate("nginx")] }
  );
});

await test("rejects a requested tag that differs from the target's canonical tag", () => {
  for (const tags of [[], ["nginx-1.30.7"]]) {
    const result = cli(tags.map(tagRef).join(""), "nginx", "nginx-1.30.6");
    assert.ifError(result.error);
    assert.equal(result.status, 1);
    assert.match(result.stderr, /Expected canonical tag/u);
    assert.equal(result.stdout, "");
  }
  assert.deepEqual(select([], "nginx", "nginx-1.30.7"), {
    include: [candidate("nginx")]
  });
});

await test("fails without a partial matrix when the remote tag listing is malformed", () => {
  for (const line of [
    "indeterminate\n",
    "invalid-oid\trefs/tags/nginx-1.30.7\n",
    `${"a".repeat(40)}\trefs/heads/main\n`,
    tagRef(""),
    tagRef("nginx-1.30.7^{}"),
    tagRef("nginx-1.30.7\tunexpected"),
    "\n"
  ]) {
    const result = cli(tagRef("dnsmasq-2.93") + line);
    assert.ifError(result.error);
    assert.equal(result.status, 1);
    assert.equal(result.stdout, "");
  }
});
