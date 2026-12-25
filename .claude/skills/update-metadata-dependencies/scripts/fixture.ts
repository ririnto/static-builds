import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { readFileSync, writeFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

export const manifest = (first: string, second: string) => `{
  "first": { "env": { "SERVICE_VERSION": "${first}", "MUSL_BUILD_IMAGE": "alpine:3.23.8", "GLIBC_BUILD_IMAGE": "golang:1-trixie" },
    "downloads": [{ "url": "https://project.example/source-{SERVICE_VERSION}.tgz", "name": "source-{SERVICE_VERSION}.tgz" }] },
  "second": { "env": { "SERVICE_VERSION": "${second}" },
    "downloads": [{ "url": "https://project.example/source-{SERVICE_VERSION}.tgz", "name": "source-{SERVICE_VERSION}.tgz" }] },
  "independent": { "env": { "SERVICE_VERSION": "3.4.8" },
    "downloads": [{ "url": "https://other.example/source-{SERVICE_VERSION}.tgz", "name": "other-{SERVICE_VERSION}.tgz" }] }
}
`;
export const evidence = {
  support: "https://project.example/support",
  release: "https://project.example/releases/3.4.9",
  artifacts: ["https://project.example/source-3.4.9.tgz"]
};
export const plan = {
  kind: "source",
  key: "SERVICE_VERSION",
  old: "3.4.8",
  next: "3.4.9",
  lane: "3.4",
  channel: "lts",
  targets: ["first", "second"],
  evidence
};
export const metadata = manifest(plan.old, plan.old);

const script = fileURLToPath(new URL("update.ts", import.meta.url));
export const fixture = (root: string, source = metadata) => {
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
