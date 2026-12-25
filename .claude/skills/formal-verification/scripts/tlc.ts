import { spawnSync } from "node:child_process";
import path from "node:path";
import { fileURLToPath } from "node:url";

export const runTlc = (
  model: URL,
  config: URL,
  temporary: string,
  ...options: string[]
) => {
  const result = spawnSync(
    "tlaplus",
    [
      "check",
      fileURLToPath(model),
      "--config",
      fileURLToPath(config),
      "--java-option=-Xmx512m",
      "--",
      "-workers",
      "1",
      "-noGenerateSpecTE",
      "-metadir",
      path.join(temporary, "states"),
      ...options
    ],
    {
      encoding: "utf-8",
      maxBuffer: 8 * 1024 * 1024,
      timeout: 60_000
    }
  );
  const log = `${result.stdout ?? ""}${result.stderr ?? ""}`;
  process.stdout.write(log);
  if (
    result.error ||
    result.status !== 0 ||
    !log.includes("Model checking completed. No error has been found.")
  ) {
    throw new Error(
      `TLC did not complete successfully (exit ${result.status}). ${result.error ?? ""}`
    );
  }
};
