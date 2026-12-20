import { readFileSync } from "node:fs";

interface Candidate {
  prefix: string;
  tag: string;
  target: string;
  version: string;
}

const isRecord = (value: unknown): value is Record<string, unknown> =>
  typeof value === "object" && value !== null && !Array.isArray(value);

const [tagList, selected, expectedTag, ...extra] = process.argv.slice(2);
if (!tagList || extra.length > 0) {
  throw new Error("Usage: select-releases.ts <tag-refs> [target [tag]]");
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
if (expectedTag !== undefined && expectedTag !== requested[0]?.tag) {
  throw new Error(
    `Expected canonical tag ${requested[0]?.tag} for ${selected}`
  );
}

const tagged = new Set<string>();
const lines = readFileSync(tagList, "utf-8").split("\n");
if (lines.at(-1) === "") {
  lines.pop();
}
const tagRef =
  /^[0-9a-f]{40}(?:[0-9a-f]{24})?\trefs\/tags\/(?<tag>[^\t\r\n ^]+)$/u;
for (const line of lines) {
  const tag = tagRef.exec(line)?.groups?.tag;
  if (tag === undefined) {
    throw new Error("Invalid remote tag ref");
  }
  const match = longestFirst.find(([prefix]) => tag.startsWith(`${prefix}-`));
  if (match) {
    const [prefix, { target, version }] = match;
    const revision = tag.slice(prefix.length + 1);
    const suffix = revision.slice(version.length);
    if (
      revision.startsWith(version) &&
      (suffix === "" || /^\.\d+$/u.test(suffix) || /^-.+$/u.test(suffix))
    ) {
      tagged.add(target);
    }
  }
}

console.log(
  JSON.stringify({
    include: requested
      .filter(({ target }) => !tagged.has(target))
      .map(({ prefix: _prefix, ...candidate }) => candidate)
  })
);
