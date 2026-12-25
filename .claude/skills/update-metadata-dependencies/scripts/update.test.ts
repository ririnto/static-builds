import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { mkdtempDisposableSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { test } from "node:test";
import { fileURLToPath } from "node:url";

const metadata = `{
  "first": { "env": { "SERVICE_VERSION": "3.4.8", "MUSL_BUILD_IMAGE": "alpine:3.23.8", "GLIBC_BUILD_IMAGE": "golang:1-trixie" },
    "downloads": [{ "url": "https://project.example/source-{SERVICE_VERSION}.tgz", "name": "source-{SERVICE_VERSION}.tgz" }] },
  "second": { "env": { "SERVICE_VERSION": "3.4.8" },
    "downloads": [{ "url": "https://project.example/source-{SERVICE_VERSION}.tgz", "name": "source-{SERVICE_VERSION}.tgz" }] },
  "independent": { "env": { "SERVICE_VERSION": "3.4.8" },
    "downloads": [{ "url": "https://other.example/source-{SERVICE_VERSION}.tgz", "name": "other-{SERVICE_VERSION}.tgz" }] }
}
`;
const evidence = {
  support: "https://project.example/support",
  release: "https://project.example/releases/3.4.9",
  artifacts: ["https://project.example/source-3.4.9.tgz"]
};
const plan = {
  kind: "source",
  key: "SERVICE_VERSION",
  old: "3.4.8",
  next: "3.4.9",
  lane: "3.4",
  channel: "lts",
  targets: ["first", "second"],
  evidence
};
const image = {
  ...plan,
  kind: "image",
  key: "MUSL_BUILD_IMAGE",
  old: "alpine:3.23.8",
  next: "alpine:3.23.9",
  lane: "3.23",
  targets: ["first"],
  evidence: {
    ...evidence,
    artifacts: ["https://registry.example/alpine/tags"]
  }
};
const script = fileURLToPath(new URL("update.ts", import.meta.url));
const fixture = (root: string, source = metadata) => {
  const file = path.join(root, "metadata.json");
  const input = path.join(root, "plan.json");
  writeFileSync(file, source);
  return {
    contents: () => readFileSync(file, "utf-8"),
    file,
    run: (settings: unknown, write: boolean, raw?: string) => {
      writeFileSync(input, raw ?? JSON.stringify(settings));
      const result = spawnSync(
        process.execPath,
        [
          script,
          "--metadata",
          file,
          "--plan",
          input,
          ...(write ? ["--write"] : [])
        ],
        { encoding: "utf-8" }
      );
      assert.ifError(result.error);
      assert.equal(result.signal, null);
      return result;
    }
  };
};

await test("previews without writing and updates exactly the coupled source pins", () => {
  using temp = mkdtempDisposableSync(
    path.join(tmpdir(), "metadata-update-test-")
  );
  const { contents, run } = fixture(temp.path);
  const preview = run(plan, false);
  assert.equal(preview.status, 0, preview.stderr);
  assert.deepEqual(JSON.parse(preview.stdout), { mode: "preview", ...plan });
  assert.equal(contents(), metadata);
  const write = run(plan, true);
  assert.equal(write.status, 0, write.stderr);
  assert.equal(
    contents(),
    metadata
      .replace('"3.4.8"', '"3.4.9"')
      .replace(
        '"second": { "env": { "SERVICE_VERSION": "3.4.8"',
        '"second": { "env": { "SERVICE_VERSION": "3.4.9"'
      )
  );
});

await test("rejects out-of-lane, stale, unsupported and incomplete plans without touching metadata", () => {
  using temp = mkdtempDisposableSync(
    path.join(tmpdir(), "metadata-update-test-")
  );
  const { contents, run } = fixture(temp.path);
  const rows = [
    [{ ...plan, next: "3.5.1" }, /outside the reviewed release lane/u],
    [{ ...plan, next: "3.4.10-rc1" }, /stable numeric/u],
    [{ ...plan, old: "3.4.7" }, /Stale pin/u],
    [{ ...plan, channel: "unsupported" }, /stable or lts/u],
    [{ ...plan, targets: ["first"] }, /Include coupled target second/u],
    [
      { ...plan, evidence: { ...evidence, support: "https:project.example" } },
      /HTTPS/u
    ],
    [
      {
        ...plan,
        evidence: { ...evidence, release: "https:///project.example" }
      },
      /HTTPS/u
    ],
    [
      {
        ...plan,
        evidence: { ...evidence, release: "https://pro\nject.example" }
      },
      /HTTPS/u
    ],
    [
      {
        ...plan,
        evidence: { ...evidence, support: "https://project.example\\docs" }
      },
      /HTTPS/u
    ],
    [{ ...plan, targets: [] }, /Expected a nonempty target list/u],
    [{ ...plan, targets: ["first", "first"] }, /Duplicate target/u],
    [
      { ...plan, targets: ["first", "independent", "second"] },
      /distinct source templates/u
    ],
    [
      {
        ...plan,
        targets: ["first"],
        evidence: {
          ...evidence,
          artifacts: ["https://other.example/wrong.tgz"]
        }
      },
      /every rendered source archive/u
    ]
  ] as const;
  for (const [settings, diagnostic] of rows) {
    const failure = run(settings, true);
    assert.equal(failure.status, 1, failure.stderr);
    assert.match(failure.stderr, diagnostic);
    assert.equal(contents(), metadata);
  }
});

await test("refuses a partial update when a drifted source pin shares only one template", () => {
  using temp = mkdtempDisposableSync(
    path.join(tmpdir(), "metadata-update-test-")
  );
  const drifted = metadata.replace(
    '"second": { "env": { "SERVICE_VERSION": "3.4.8" },\n    "downloads": [',
    `"second": { "env": { "SERVICE_VERSION": "3.4.7" },
    "downloads": [{ "url": "https://other.example/patch-{SERVICE_VERSION}.tgz" },`
  );
  const { contents, run } = fixture(temp.path, drifted);
  assert.match(
    run({ ...plan, targets: ["first"] }, true).stderr,
    /Include coupled target second/u
  );
  assert.match(run(plan, true).stderr, /Stale pin for second/u);
  assert.equal(contents(), drifted);
});

await test("rejects missing downloads on an unselected source target after checking earlier targets", () => {
  using temp = mkdtempDisposableSync(
    path.join(tmpdir(), "metadata-update-test-")
  );
  const malformed = metadata.replace(
    '"independent": { "env": { "SERVICE_VERSION": "3.4.8" },\n    "downloads":',
    '"independent": { "env": { "SERVICE_VERSION": "3.4.8" },\n    "other":'
  );
  const { contents, run } = fixture(temp.path, malformed);
  assert.match(
    run({ ...plan, targets: ["first"] }, true).stderr,
    /Include coupled target second/u
  );
  const failure = run(plan, true);
  assert.equal(failure.status, 1);
  assert.match(failure.stderr, /Expected target downloads/u);
  assert.equal(contents(), malformed);
});

await test("refuses invalid JSON and duplicate keys in either input", () => {
  using temp = mkdtempDisposableSync(
    path.join(tmpdir(), "metadata-update-test-")
  );
  const { run } = fixture(temp.path);
  assert.notEqual(run(plan, true, "{").status, 0);
  assert.match(
    run(
      plan,
      true,
      JSON.stringify(plan).replace('"old":', '"old":"3.4.7","old":')
    ).stderr,
    /keys must be unique/u
  );
  const malformed = metadata.replace(
    '"SERVICE_VERSION":',
    '"SERVICE_VERSION":"3.4.7", "SERVICE_VERSION":'
  );
  const duplicate = fixture(temp.path, malformed);
  assert.match(duplicate.run(plan, true).stderr, /keys must be unique/u);
  assert.equal(duplicate.contents(), malformed);
});

await test("refuses invalid UTF-8 without rewriting otherwise unrelated bytes", () => {
  using temp = mkdtempDisposableSync(
    path.join(tmpdir(), "metadata-update-test-")
  );
  const { file, run } = fixture(temp.path);
  const bytes = Buffer.from(metadata.replace("other-", "é-"));
  bytes[bytes.indexOf(Buffer.from("é"))] = 255;
  writeFileSync(file, bytes);
  const result = run(plan, true);
  assert.equal(result.status, 1);
  assert.match(result.stderr, /encoded data was not valid/u);
  assert.deepEqual(readFileSync(file), bytes);
});

await test("updates a fixed image in place but refuses mixed series, variants and moving tags", () => {
  using temp = mkdtempDisposableSync(
    path.join(tmpdir(), "metadata-update-test-")
  );
  const { contents, run } = fixture(temp.path);
  assert.match(
    run({ ...image, next: "alpine:3.24.1" }, true).stderr,
    /outside the reviewed release lane/u
  );
  assert.match(
    run({ ...image, next: "debian:3.23.9" }, true).stderr,
    /repository and variant/u
  );
  assert.match(
    run({ ...image, next: "alpine:3.23.9-slim" }, true).stderr,
    /repository and variant/u
  );
  assert.match(
    run(
      {
        ...image,
        key: "GLIBC_BUILD_IMAGE",
        old: "golang:1-trixie",
        next: "golang:1-alpine"
      },
      true
    ).stderr,
    /repository and variant/u
  );
  assert.match(
    run(
      {
        ...image,
        key: "GLIBC_BUILD_IMAGE",
        old: "golang:1-trixie",
        next: "golang:1-trixie"
      },
      true
    ).stderr,
    /outside the reviewed release lane/u
  );
  assert.equal(contents(), metadata);
  const result = run(image, true);
  assert.equal(result.status, 0, result.stderr);
  assert.equal(contents(), metadata.replace("alpine:3.23.8", "alpine:3.23.9"));
});

await test("requires all targets that share the old image pin even without downloads", () => {
  using temp = mkdtempDisposableSync(
    path.join(tmpdir(), "metadata-update-test-")
  );
  const source = JSON.stringify({
    first: { env: { MUSL_BUILD_IMAGE: "alpine:3.23.8" } },
    second: { env: { MUSL_BUILD_IMAGE: "alpine:3.23.8" } },
    independent: { env: { MUSL_BUILD_IMAGE: "alpine:3.23.7" } }
  });
  const { contents, run } = fixture(temp.path, source);
  const failure = run(image, true);
  assert.equal(failure.status, 1);
  assert.match(failure.stderr, /Include coupled target second/u);
  assert.equal(contents(), source);
  const result = run({ ...image, targets: ["first", "second"] }, true);
  assert.equal(result.status, 0, result.stderr);
  assert.equal(contents(), source.replaceAll("alpine:3.23.8", "alpine:3.23.9"));
});

await test("updates coupled UBI 10 minimal build revisions only within the same lane", () => {
  using temp = mkdtempDisposableSync(
    path.join(tmpdir(), "metadata-update-test-")
  );
  const old = "redhat/ubi10-minimal:10.3-99";
  const next = "redhat/ubi10-minimal:10.3-100";
  const key = "UBI10_VERIFY_IMAGE";
  const targets = ["first", "second"];
  const source = JSON.stringify(
    Object.fromEntries(
      targets.map((target) => [target, { env: { [key]: old } }])
    )
  );
  const ubi = { ...image, key, old, next, lane: "10.3", targets };
  const { contents, run } = fixture(temp.path, source);
  for (const settings of [
    { ...ubi, next: "redhat/ubi10-minimal:10.4-100" },
    { ...ubi, next: "redhat/ubi10-minimal:10.3-100-source" },
    { ...ubi, next: "redhat/ubi10-minimal:10.3.100" },
    { ...ubi, next: "redhat/ubi10-minimal:10.3-98" },
    { ...ubi, old: "redhat/ubi10-minimal:10.3-98" },
    { ...ubi, targets: ["first"] }
  ]) {
    assert.equal(run(settings, true).status, 1);
    assert.equal(contents(), source);
  }
  const result = run(ubi, true);
  assert.equal(result.status, 0, result.stderr);
  assert.equal(contents(), source.replaceAll(old, next));
});

await test("uses the reviewed stable source lane without broadening fixed lanes", () => {
  using temp = mkdtempDisposableSync(
    path.join(tmpdir(), "metadata-update-test-")
  );
  for (const [old, next, lane] of [
    ["1.11.1", "1.12.0", "1"],
    ["0.62.0", "0.64.0", "0"],
    ["36.2", "37.1", "rolling"]
  ]) {
    const source = metadata.replaceAll("3.4.8", old);
    const { contents, run } = fixture(temp.path, source);
    const stable = {
      ...plan,
      old,
      next,
      lane,
      channel: "stable",
      evidence: {
        ...evidence,
        artifacts: [`https://project.example/source-${next}.tgz`]
      }
    };
    assert.equal(run({ ...stable, channel: "lts" }, true).status, 1);
    assert.equal(contents(), source);
    const result = run(stable, true);
    assert.equal(result.status, 0, result.stderr);
    assert.equal(
      contents(),
      source
        .replace(`"${old}"`, `"${next}"`)
        .replace(
          `"second": { "env": { "SERVICE_VERSION": "${old}"`,
          `"second": { "env": { "SERVICE_VERSION": "${next}"`
        )
    );
  }
  const fixed = metadata.replaceAll(
    '"SERVICE_VERSION": "3.4.8"',
    '"SERVICE_VERSION": "3.4.8", "SERVICE_VERSION_SERIES": "3.4"'
  );
  const { contents, run } = fixture(temp.path, fixed);
  const broader = {
    ...plan,
    next: "3.5.0",
    lane: "rolling",
    channel: "stable",
    evidence: {
      ...evidence,
      artifacts: ["https://project.example/source-3.5.0.tgz"]
    }
  };
  assert.equal(run(broader, true).status, 1);
  assert.equal(contents(), fixed);
  assert.equal(
    run({ ...image, lane: "rolling", channel: "stable" }, true).status,
    1
  );
  assert.equal(contents(), fixed);
});
