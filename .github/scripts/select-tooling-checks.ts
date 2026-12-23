import { execFileSync } from "node:child_process";

const git = (...arguments_: string[]) =>
  execFileSync("git", arguments_, { encoding: "utf-8" });

const objectId = /^[\da-f]{40}$/u;
const regularEdit = /^:100644 100644 [\da-f]{40} [\da-f]{40} M$/u;

const isDocsOnly = () => {
  const { GITHUB_EVENT_NAME, GITHUB_SHA, PR_BASE_SHA, PR_HEAD_SHA } =
    process.env;
  const revisions = [GITHUB_SHA, PR_BASE_SHA, PR_HEAD_SHA];
  if (
    GITHUB_EVENT_NAME !== "pull_request" ||
    revisions.some((sha) => sha === undefined || !objectId.test(sha))
  ) {
    return false;
  }
  try {
    if (
      git("show", "-s", "--format=%H %P", "HEAD").trim() !== revisions.join(" ")
    ) {
      return false;
    }
    const changes = git(
      "diff",
      "--raw",
      "--no-abbrev",
      "--no-renames",
      "--ignore-submodules=none",
      "-z",
      "HEAD^1",
      "HEAD",
      "--"
    ).split("\0");
    if (
      changes.pop() !== "" ||
      changes.length === 0 ||
      changes.length % 2 !== 0
    ) {
      return false;
    }
    const manifest: unknown = JSON.parse(git("show", "HEAD:metadata.json"));
    if (
      manifest === null ||
      typeof manifest !== "object" ||
      Array.isArray(manifest)
    ) {
      return false;
    }
    const docs = new Set([
      ".github/CONTRIBUTING.md",
      "README.md",
      ...Object.keys(manifest).map((target) => `${target}/README.md`)
    ]);
    return changes.every((entry, index) =>
      index % 2 === 0 ? regularEdit.test(entry) : docs.has(entry)
    );
  } catch {
    return false;
  }
};

if (isDocsOnly()) {
  console.log("docs_only=true");
}
