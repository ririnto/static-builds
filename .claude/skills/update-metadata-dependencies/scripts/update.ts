import {
  lstatSync,
  mkdtempDisposableSync,
  readFileSync,
  renameSync,
  writeFileSync
} from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { parseArgs } from "node:util";

import { isMap, isScalar, parseDocument } from "yaml";

const decode = new TextDecoder("utf-8", { fatal: true, ignoreBOM: true });

const readDocument = (source: string) => {
  JSON.parse(source);
  const document = parseDocument(source, {
    schema: "json",
    strict: true,
    uniqueKeys: true
  });
  if (document.errors.length > 0 || !isMap(document.contents)) {
    throw new Error(document.errors[0]?.message ?? "Expected a JSON object");
  }
  return document.contents;
};

const object = (value: unknown): Record<string, unknown> => {
  if (typeof value !== "object" || value === null || Array.isArray(value)) {
    throw new Error("Expected a JSON object");
  }
  return Object.fromEntries(Object.entries(value));
};

const member = (record: Record<string, unknown>, key: string) => {
  const value = Object.hasOwn(record, key) ? record[key] : undefined;
  if (typeof value !== "string" || value.length === 0) {
    throw new Error(`Expected nonempty ${key}`);
  }
  return value;
};

const uniqueStrings = (value: unknown, key: string) => {
  if (!Array.isArray(value) || value.length === 0) {
    throw new Error(`Expected a nonempty ${key} list`);
  }
  const values: unknown[] = value;
  const strings = values.map((entry) => member({ entry }, "entry"));
  if (new Set(strings).size !== strings.length) {
    throw new Error(`Duplicate ${key}`);
  }
  return strings;
};

const https = (value: string) => {
  // URL repairs missing slashes and strips tabs and newlines from the input.
  if (!/^https:\/\/[^/]/iu.test(value) || /[\s\\]/u.test(value)) {
    throw new Error(
      "Expected an absolute HTTPS URL without whitespace or backslashes"
    );
  }
  const url = new URL(value);
  if (url.username || url.password) {
    throw new Error("Evidence must use HTTPS without embedded credentials");
  }
  return value;
};

const numeric = /^(?:0|[1-9][0-9]*)(?:\.(?:0|[1-9][0-9]*))*$/u;
const imageTag =
  /^(?<image>[^\s@]+):(?<number>[0-9.]+)(?<variant>[-A-Za-z][A-Za-z0-9._-]*)?$/u;

const releaseNumber = (pin: string, kind: string) => {
  if (kind === "source") {
    return { number: pin, image: undefined, variant: undefined };
  }
  const groups = imageTag.exec(pin)?.groups;
  if (groups?.number === undefined || groups.image === undefined) {
    throw new Error("Expected a fixed numeric image tag");
  }
  if (
    groups.variant !== undefined &&
    /(?:^|[-_.])(?:alpha|beta|rc|preview)(?:\d|[-_.]|$)/iu.test(groups.variant)
  ) {
    throw new Error("Prerelease image tags are not supported");
  }
  if (
    groups.image === "redhat/ubi10-minimal" &&
    /^10\.[0-9]+$/u.test(groups.number) &&
    groups.variant !== undefined &&
    /^-[1-9][0-9]*$/u.test(groups.variant)
  ) {
    return {
      number: `${groups.number}.${groups.variant.slice(1)}`,
      image: groups.image,
      format: "ubi-build-revision",
      variant: undefined
    };
  }
  return {
    number: groups.number,
    image: groups.image,
    variant: groups.variant
  };
};

const checkUpgrade = (
  old: string,
  next: string,
  lane: string,
  kind: string,
  channel: string
) => {
  const before = releaseNumber(old, kind);
  const after = releaseNumber(next, kind);
  if (
    before.image !== after.image ||
    before.variant !== after.variant ||
    before.format !== after.format
  ) {
    throw new Error("The image repository and variant must not change");
  }
  const stableSource = kind === "source" && channel === "stable";
  const boundary = stableSource && lane === "rolling" ? [] : lane.split(".");
  if (
    ![before.number, after.number].every((value) => numeric.test(value)) ||
    (boundary.length > 0 && !numeric.test(lane))
  ) {
    throw new Error(
      "Only stable numeric releases in an explicit lane are supported"
    );
  }
  const previous = before.number.split(".");
  const candidate = after.number.split(".");
  const maximumLaneLength = Math.min(2, previous.length - 1);
  if (
    maximumLaneLength < 1 ||
    boundary.length > maximumLaneLength ||
    (!stableSource && boundary.length !== maximumLaneLength) ||
    previous.length !== candidate.length ||
    boundary.some(
      (part, index) => part !== previous[index] || part !== candidate[index]
    )
  ) {
    throw new Error(
      "Candidate or current pin falls outside the reviewed release lane"
    );
  }
  const index = previous.findIndex(
    (part, position) => part !== candidate[position]
  );
  if (
    index === -1 ||
    BigInt(candidate[index] ?? "") <= BigInt(previous[index] ?? "")
  ) {
    throw new Error("Candidate must be newer than the current pin");
  }
};

const sourceTemplates = (row: Record<string, unknown>, key: string) => {
  if (!Array.isArray(row.downloads)) {
    throw new TypeError("Expected target downloads");
  }
  const downloads: unknown[] = row.downloads;
  return downloads
    .map((download) => member(object(download), "url"))
    .filter((url) => url.includes(`{${key}}`))
    .toSorted();
};

const snapshot = (value: string, row: Record<string, unknown>) =>
  https(
    value.replaceAll(/\{[A-Z0-9_]+\}/gu, (token) =>
      member(row, token.slice(1, -1))
    )
  );

const readPlan = (file: string) => {
  const planSource = decode.decode(readFileSync(file));
  readDocument(planSource);
  const plan = object(JSON.parse(planSource) as unknown);
  const kind = member(plan, "kind");
  if (kind !== "source" && kind !== "image") {
    throw new Error("Expected source or image kind");
  }
  const key = member(plan, "key");
  if (
    (kind === "source" && !/^[A-Z0-9_]+_VERSION$/u.test(key)) ||
    (kind === "image" && !/^[A-Z0-9_]+_IMAGE$/u.test(key))
  ) {
    throw new Error("Expected a source version or image key");
  }
  const old = member(plan, "old");
  const next = member(plan, "next");
  const lane = member(plan, "lane");
  const channel = member(plan, "channel");
  if (channel !== "stable" && channel !== "lts") {
    throw new Error("Expected stable or lts channel");
  }
  const evidence = object(plan.evidence);
  const support = https(member(evidence, "support"));
  const release = https(member(evidence, "release"));
  const artifacts = uniqueStrings(evidence.artifacts, "artifact").map(https);
  const targets = uniqueStrings(plan.targets, "target").toSorted();
  checkUpgrade(old, next, lane, kind, channel);
  return {
    kind,
    key,
    old,
    next,
    lane,
    channel,
    targets,
    evidence: { support, release, artifacts }
  };
};

const run = () => {
  const { values } = parseArgs({
    options: {
      metadata: {
        default: fileURLToPath(
          new URL("../../../../metadata.json", import.meta.url)
        ),
        type: "string"
      },
      plan: { type: "string" },
      write: { default: false, type: "boolean" }
    }
  });
  if (values.plan === undefined || values.plan.length === 0) {
    throw new Error(
      "Usage: update --plan plan.json [--metadata metadata.json] [--write]"
    );
  }
  const plan = readPlan(values.plan);
  const {
    kind,
    key,
    old,
    next,
    targets,
    evidence: { artifacts }
  } = plan;
  const file = values.metadata;
  const stat = lstatSync(file);
  if (!stat.isFile()) {
    throw new Error("Expected a regular metadata file");
  }
  const bytes = readFileSync(file);
  const source = decode.decode(bytes);
  const document = readDocument(source);
  const metadata = object(JSON.parse(source) as unknown);
  const refs = targets.map((target) => {
    const row = object(
      Object.hasOwn(metadata, target) ? metadata[target] : undefined
    );
    const env = object(row.env);
    const seriesKey = `${key}_SERIES`;
    if (Object.hasOwn(env, seriesKey) && member(env, seriesKey) !== plan.lane) {
      throw new Error(`Keep the declared release series for ${target}.${key}`);
    }
    if (member(env, key) !== old) {
      throw new Error(`Stale pin for ${target}.${key}`);
    }
    const templates = kind === "source" ? sourceTemplates(row, key) : [];
    if (kind === "source" && templates.length === 0) {
      throw new Error(`No matching source download for ${target}.${key}`);
    }
    return { target, templates, env };
  });
  const firstTemplates = refs[0]?.templates;
  if (
    refs.some(
      ({ templates }) =>
        JSON.stringify(templates) !== JSON.stringify(firstTemplates)
    )
  ) {
    throw new Error("Use separate plans for distinct source templates");
  }
  const expected = new Set(
    refs.flatMap(({ env, templates }) =>
      templates.map((template) => snapshot(template, { ...env, [key]: next }))
    )
  );
  if (
    kind === "source" &&
    (expected.size !== artifacts.length ||
      artifacts.some((url) => !expected.has(url)))
  ) {
    throw new Error("Evidence must match every rendered source archive");
  }
  const sharedTemplates = new Set(firstTemplates);
  for (const [target, value] of Object.entries(metadata)) {
    const row = object(value);
    const env = object(row.env);
    if (
      Object.hasOwn(env, key) &&
      !targets.includes(target) &&
      (kind === "image"
        ? env[key] === old
        : sourceTemplates(row, key).some((template) =>
            sharedTemplates.has(template)
          ))
    ) {
      throw new Error(`Include coupled target ${target}`);
    }
  }
  const ranges = targets.map((target) => {
    const node = document.getIn([target, "env", key], true);
    if (!isScalar(node) || node.value !== old || !node.range) {
      throw new Error(`Cannot safely edit ${target}.${key}`);
    }
    return node.range;
  });
  let result = source;
  for (const [start, end] of ranges.toSorted((a, b) => b[0] - a[0])) {
    result = result.slice(0, start) + JSON.stringify(next) + result.slice(end);
  }
  readDocument(result);
  if (values.write) {
    using temporary = mkdtempDisposableSync(
      path.join(path.dirname(file), ".metadata-update-")
    );
    const candidate = path.join(temporary.path, "metadata.json");
    writeFileSync(candidate, result, { mode: stat.mode % 0o1000 });
    if (!readFileSync(file).equals(bytes)) {
      throw new Error("Metadata changed during review");
    }
    renameSync(candidate, file);
  }
  console.log(
    JSON.stringify(
      {
        mode: values.write ? "write" : "preview",
        ...plan
      },
      null,
      2
    )
  );
};

try {
  run();
} catch (error) {
  console.error(error instanceof Error ? error.message : error);
  process.exitCode = 1;
}
