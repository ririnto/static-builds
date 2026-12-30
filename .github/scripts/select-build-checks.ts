import { execFileSync } from "node:child_process";
import { isDeepStrictEqual } from "node:util";

const [variant, event, ...extra] = process.argv.slice(2);
if (
  (variant !== "musl" && variant !== "glibc") ||
  (event !== "pull_request" &&
    (variant !== "glibc" || event !== "workflow_dispatch")) ||
  extra.length > 0
) {
  throw new Error(
    "Usage: select-build-checks.ts <musl|glibc> pull_request or select-build-checks.ts glibc workflow_dispatch"
  );
}

const git = (...arguments_: string[]) =>
  execFileSync("git", arguments_, { encoding: "utf-8" });

const isRecord = (value: unknown): value is Record<string, unknown> =>
  typeof value === "object" && value !== null && !Array.isArray(value);

const readManifest = (revision: string): Record<string, unknown> => {
  const manifest: unknown = JSON.parse(
    git("show", `${revision}:metadata.json`)
  );
  if (!isRecord(manifest) || Object.keys(manifest).length === 0) {
    throw new Error(`Expected a nonempty target manifest at ${revision}`);
  }
  for (const [target, entry] of Object.entries(manifest)) {
    if (!target || /[^\w-]/u.test(target) || !isRecord(entry)) {
      throw new Error(`Invalid target metadata at ${revision}: ${target}`);
    }
  }
  return manifest;
};

const manifest = readManifest("HEAD");
const targets = Object.keys(manifest).toSorted();
let selected = targets;
if (event === "pull_request") {
  const previous = readManifest("HEAD^1");
  const changed = git(
    "diff",
    "--name-only",
    "--no-renames",
    "-z",
    "HEAD^1",
    "HEAD",
    "--"
  )
    .split("\0")
    .filter(
      (file) =>
        file.length > 0 &&
        !file.endsWith(".md") &&
        !(
          (file.startsWith("cmd/") || file.startsWith("internal/")) &&
          file.endsWith("_test.go")
        )
    );
  const checkWorkflow =
    variant === "musl"
      ? ".github/workflows/check-builds.yml"
      : ".github/workflows/check-glibc.yml";
  const sharedFiles = new Set([
    ".dockerignore",
    ".goreleaser.yaml",
    "compose.yaml",
    "Taskfile.yaml",
    "go.mod",
    "go.sum"
  ]);
  const sharedDirectories = [
    "cmd/",
    "internal/",
    ".github/actions/download-sources/",
    ".github/actions/setup-buildkit/"
  ];
  if (
    !changed.some(
      (file) =>
        file === checkWorkflow ||
        sharedFiles.has(file) ||
        sharedDirectories.some((directory) => file.startsWith(directory))
    )
  ) {
    const otherDockerfile =
      variant === "musl" ? "glibc.Dockerfile" : "musl.Dockerfile";
    selected = targets.filter(
      (target) =>
        !isDeepStrictEqual(previous[target], manifest[target]) ||
        changed.some(
          (file) =>
            file.startsWith(`${target}/`) &&
            file !== `${target}/${otherDockerfile}`
        )
    );
  }
}

console.log(
  JSON.stringify({
    include: selected.flatMap((target) =>
      (target === "vector" ? ["amd64"] : ["amd64", "arm64"]).map((arch) => ({
        arch,
        target
      }))
    )
  })
);
