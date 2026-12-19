import { readFileSync } from "node:fs";

interface Candidate {
  prefix: string;
  tag: string;
  target: string;
  version: string;
}

const isRecord = (value: unknown): value is Record<string, unknown> =>
  typeof value === "object" && value !== null && !Array.isArray(value);

const [releaseList, selected, ...extra] = process.argv.slice(2);
if (!releaseList || extra.length > 0) {
  throw new Error("Usage: select-releases.ts <releases.jsonl> [target]");
}

const manifest: unknown = JSON.parse(
  readFileSync(new URL("../../metadata.json", import.meta.url), "utf-8")
);
if (!isRecord(manifest) || Object.keys(manifest).length === 0) {
  throw new Error("Expected a nonempty release manifest");
}
const candidates = Object.entries(manifest).map(
  ([target, value]): Candidate => {
    if (
      !isRecord(value) ||
      typeof value.tag_prefix !== "string" ||
      !/^[\w-]+$/u.test(value.tag_prefix) ||
      !/^[\w-]+$/u.test(target) ||
      typeof value.version_env_var !== "string" ||
      !isRecord(value.env)
    ) {
      throw new Error(`Invalid release metadata for ${target}`);
    }
    const version = value.env[value.version_env_var];
    if (typeof version !== "string" || !/^[\w][\w.+-]*$/u.test(version)) {
      throw new Error(`Invalid upstream version for ${target}`);
    }
    return {
      prefix: value.tag_prefix,
      tag: `${value.tag_prefix}-${version}`,
      target,
      version
    };
  }
);
const prefixes = new Map(
  candidates.map((candidate) => [candidate.prefix, candidate])
);
if (prefixes.size !== candidates.length) {
  throw new Error("Release tag prefixes must be unique");
}
const healthcheck = prefixes.get("nginx-upstream-healthcheck");
if (healthcheck && !prefixes.has("nginx-resty-upstream-healthcheck")) {
  prefixes.set("nginx-resty-upstream-healthcheck", healthcheck);
}
const longestFirst = [...prefixes].toSorted(([a], [b]) => b.length - a.length);
const requested = candidates.filter(
  ({ target }) => selected === undefined || selected === target
);
if (requested.length === 0) {
  throw new Error(`Unknown release target ${selected}`);
}

const uploaded = new Set<string>();
for (const line of readFileSync(releaseList, "utf-8")
  .split("\n")
  .filter(Boolean)) {
  const release: unknown = JSON.parse(line);
  if (
    !isRecord(release) ||
    (release.body !== undefined &&
      release.body !== null &&
      typeof release.body !== "string") ||
    typeof release.tag_name !== "string" ||
    typeof release.draft !== "boolean" ||
    !Array.isArray(release.assets)
  ) {
    throw new Error("Invalid GitHub release response");
  }
  const tag = release.tag_name;
  const assets: unknown[] = release.assets;
  const names = new Set<string>();
  for (const asset of assets) {
    if (
      !isRecord(asset) ||
      typeof asset.name !== "string" ||
      typeof asset.size !== "number" ||
      typeof asset.state !== "string"
    ) {
      throw new Error(`Invalid GitHub release asset for ${tag}`);
    }
    if (asset.state === "uploaded" && asset.size > 0) {
      names.add(asset.name);
    }
  }
  const match = longestFirst.find(([prefix]) => tag.startsWith(`${prefix}-`));
  if (match && !release.draft) {
    const [prefix, { target, version }] = match;
    const revision = tag.slice(prefix.length + 1);
    const suffix = revision.slice(version.length);
    if (
      revision.startsWith(version) &&
      (suffix === "" || /^\.\d+$/u.test(suffix) || /^-.+$/u.test(suffix))
    ) {
      const archive = `${target}-${tag}.tgz`;
      const versionArchive = `${version}.tgz`;
      const muslArchive = `${version}-musl.tgz`;
      const hasPair = (name: string) =>
        names.has(name) && names.has(`${name}.sha256`);
      const dual =
        (release.body ?? "").includes("<!-- static-builds:dual-libc-v1 -->") ||
        /^-libc-\d+$/u.test(suffix) ||
        assets.some(
          (asset) =>
            isRecord(asset) &&
            (asset.name === muslArchive ||
              asset.name === `${muslArchive}.sha256`)
        );
      const complete = dual
        ? hasPair(versionArchive) && hasPair(muslArchive)
        : hasPair(versionArchive) ||
          hasPair(archive) ||
          names.has(`${tag}.tgz`) ||
          names.has(`${tag}.tar.gz`) ||
          names.has(`${target}-${tag}.tar.gz`);
      if (complete) {
        uploaded.add(target);
      }
    }
  }
}

console.log(
  JSON.stringify({
    include: requested
      .filter(({ target }) => !uploaded.has(target))
      .map(({ prefix: _prefix, ...candidate }) => candidate)
  })
);
