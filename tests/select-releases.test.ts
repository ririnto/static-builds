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
  const releases = path.join(directory.path, "releases.jsonl");
  writeFileSync(releases, input);
  return spawnSync(process.execPath, [script, releases, ...arguments_], {
    encoding: "utf-8"
  });
};

const asset = (name: string, state = "uploaded", size = 200) => ({
  name,
  size,
  state
});
const release = (
  tag: string,
  assets: ReturnType<typeof asset>[],
  draft = false,
  body?: string | null
) => JSON.stringify({ assets, body, draft, tag_name: tag });

const candidate = (target: keyof typeof entries) => {
  const { tag_prefix: prefix, version } = entries[target];
  return { tag: `${prefix}-${version}`, target, version };
};

const select = (releases: string[], ...arguments_: string[]) => {
  const result = cli(releases.join("\n"), ...arguments_);
  assert.ifError(result.error);
  assert.equal(result.status, 0, result.stderr);
  return JSON.parse(result.stdout) as unknown;
};

await test("selects every manifest target when there are no published releases", () => {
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
  const legacy = "nginx-resty-upstream-healthcheck-1.30.7.12";
  const dnsmasq = "dnsmasq-2.93.3";
  assert.deepEqual(
    select([
      release(legacy, [asset(`${legacy}.tar.gz`)]),
      release(dnsmasq, [asset(`${dnsmasq}.tgz`)]),
      release("nginx-1.30.70-1", [asset("nginx-1.30.70-1.tgz")]),
      release("nginx-1.30.7.1-1", [asset("nginx-1.30.7.1-1.tgz")])
    ]),
    { include: [candidate("nginx"), candidate("node-exporter")] }
  );
});

await test("canonical and former automatic tags represent the same upstream version", () => {
  const canonical = "node-exporter-1.13.1";
  const historical = `${canonical}-main-${"a".repeat(40)}`;
  const complete = [canonical, historical].map((tag) => {
    const archive = `node-exporter-${tag}.tgz`;
    return release(tag, [asset(archive), asset(`${archive}.sha256`)]);
  });
  for (const existing of [[complete[0]], [complete[1]], complete]) {
    assert.deepEqual(select(existing, "node-exporter"), { include: [] });
  }
});

await test("only a published archive and checksum pair completes a current release", () => {
  const currentTag = "nginx-1.30.7-0.2.7-1";
  const archive = `nginx-${currentTag}.tgz`;
  const checksum = `${archive}.sha256`;
  const ready = [asset(archive), asset(checksum)];
  for (const releases of [
    [release(currentTag, [])],
    [release(currentTag, ready, true)],
    [release(currentTag, [asset(archive)])],
    [release(currentTag, [asset(checksum)])],
    [release(currentTag, [asset(archive, "starter"), asset(checksum)])],
    [release(currentTag, [asset(archive, "uploaded", 0), asset(checksum)])],
    [release(currentTag, [asset("other.tgz"), asset("other.tgz.sha256")])]
  ]) {
    assert.deepEqual(select(releases, "nginx"), {
      include: [candidate("nginx")]
    });
  }
  assert.deepEqual(select([release(currentTag, ready)], "nginx"), {
    include: []
  });
});

await test("version-only assets require a matching checksum and belong to their release target", () => {
  const tag = "nginx-1.30.7-1";
  const archive = "1.30.7.tgz";
  const historical = `nginx-${tag}.tgz`;
  for (const assets of [
    [asset(archive)],
    [asset(`${archive}.sha256`)],
    [asset(archive), asset(`${historical}.sha256`)],
    [asset(historical), asset(`${archive}.sha256`)],
    [asset(archive, "starter"), asset(`${archive}.sha256`)]
  ]) {
    assert.deepEqual(select([release(tag, assets)], "nginx"), {
      include: [candidate("nginx")]
    });
  }
  assert.deepEqual(
    select([release(tag, [asset(archive), asset(`${archive}.sha256`)])]),
    {
      include: [
        candidate("dnsmasq"),
        candidate("nginx-upstream-healthcheck"),
        candidate("node-exporter")
      ]
    }
  );
});

await test("keeps historical releases complete but requires both pairs for dual-format releases", () => {
  const tag = "nginx-1.30.7";
  const revision = `${tag}-libc-1`;
  const body = "<!-- static-builds:dual-libc-v1 -->\n\nRelease notes";
  const glibc = [asset("1.30.7.tgz"), asset("1.30.7.tgz.sha256")];
  const musl = [asset("1.30.7-musl.tgz"), asset("1.30.7-musl.tgz.sha256")];
  const ready = { include: [] };
  const incomplete = { include: [candidate("nginx")] };
  assert.deepEqual(select([release(tag, glibc, false, null)], "nginx"), ready);
  assert.deepEqual(
    select([release(tag, [...glibc, ...musl], false, body)], "nginx"),
    ready
  );
  assert.deepEqual(
    select([release(revision, [...glibc, ...musl], false, null)], "nginx"),
    ready
  );
  for (const partial of [
    release(tag, glibc, false, body),
    release(tag, musl, false, body),
    release(tag, [...glibc, musl[0]], false, body),
    release(tag, [...glibc, musl[1]], false, null),
    release(tag, [...glibc, asset("1.30.7-musl.tgz", "starter")], false, null),
    release(revision, glibc, false, null),
    release(revision, [...glibc, ...musl], true, body)
  ]) {
    assert.deepEqual(select([partial], "nginx"), incomplete);
  }
  assert.deepEqual(
    select(
      [release(tag, glibc, false, null), release(revision, glibc, false, body)],
      "nginx"
    ),
    ready
  );
});

await test("fails without publishing a partial release matrix when the lookup response is invalid", () => {
  for (const payload of [
    "indeterminate",
    JSON.stringify({ message: "API rate limit exceeded" }),
    JSON.stringify({ assets: [{}], draft: false, tag_name: "nginx-1.30.7-1" })
  ]) {
    const result = cli(`${release("dnsmasq-2.93", [])}\n${payload}`);
    assert.ifError(result.error);
    assert.equal(result.status, 1);
    assert.equal(result.stdout, "");
  }
});
