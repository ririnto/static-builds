import { deepStrictEqual, strictEqual } from "node:assert/strict";
import { spawnSync } from "node:child_process";
import {
  copyFileSync,
  mkdtempSync,
  readFileSync,
  rmSync,
  writeFileSync
} from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { test } from "node:test";

import { applyFixes } from "markdownlint";
import { lint } from "markdownlint/sync";

import noBoxDrawing from "./no-box-drawing.ts";
import proseFormat from "./prose-format.ts";

await test("reports the first box character and accepts an ASCII tree", () => {
  const markdown =
    "```text\n+-- root\n|   child\n\u{1F600} \u2500\u257F\n```\n";
  const { markdown: errors = [] } = lint({
    config: { default: false, "docs/no-box-drawing": true },
    customRules: [noBoxDrawing],
    strings: { markdown }
  });
  deepStrictEqual(
    errors.map(({ errorRange, fixInfo, lineNumber, ruleNames }) => ({
      errorRange,
      fixInfo,
      lineNumber,
      ruleNames
    })),
    [
      {
        errorRange: [4, 1],
        fixInfo: null,
        lineNumber: 4,
        ruleNames: ["docs/no-box-drawing"]
      }
    ]
  );
  strictEqual(applyFixes(markdown, errors), markdown);
});

await test("checks em dashes through the repository's existing rule", () => {
  const cases = [
    ["Read the guide \u2014 then run the check.\n", [1]],
    ["Read the guide, then run the check.\n", []],
    ["# A heading \u2014 an example\n", [1]],
    ['> A quoted \u2014 phrase.\n\n"An exact \u2014 quotation."\n', [1, 3]],
    ["Use `input \u2014 output` here.\n", []],
    ["Use <code>input \u2014 output</code> here.\n", []],
    ["```text\nInput \u2014 output\n```\n", []],
    ["Use [the guide](https://example.org/a\u2014b).\n", []],
    ["\u2014 outside quotes.\n\n> [!NOTE]\n> Alert \u2014 text.\n", [1, 4]],
    ["| Header |\n| --- |\n| A \u2014 value |\n", [3]]
  ] as const;
  for (const [markdown, lines] of cases) {
    const result = spawnSync(
      "pnpm",
      ["check:markdownlint-cli2", "--no-globs", "-"],
      { encoding: "utf-8", input: markdown }
    );
    strictEqual(result.error, undefined);
    const output = result.stdout + result.stderr;
    deepStrictEqual(
      [...output.matchAll(/^.+?:(?<line>\d+) error docs\/no-em-dash /gmu)].map(
        (match) => Number(match.groups?.line)
      ),
      lines,
      output
    );
  }
});

await test("reports sentence and clause joins without rewriting Markdown", () => {
  const valid = readFileSync(
    new URL("fixtures/prose-format/valid.md.txt", import.meta.url),
    "utf-8"
  );
  const invalid = readFileSync(
    new URL("fixtures/prose-format/invalid.md.txt", import.meta.url),
    "utf-8"
  );
  const results = lint({
    config: { default: false, "docs/prose-format": true },
    customRules: [proseFormat],
    strings: { invalid, valid }
  });
  deepStrictEqual(results.valid, []);
  deepStrictEqual(
    results.invalid?.map(({ errorDetail, lineNumber, ruleNames }) => ({
      errorDetail,
      lineNumber,
      ruleNames
    })),
    [1, 3, 5, 7, 9, 12, 14, 16].map((lineNumber) => ({
      errorDetail:
        lineNumber === 7 || lineNumber === 16
          ? "Do not join prose with semicolons."
          : "Put each sentence on its own source line.",
      lineNumber,
      ruleNames: ["docs/prose-format"]
    }))
  );
  strictEqual(applyFixes(invalid, results.invalid ?? []), invalid);
});

await test("requires a reason for each CommonJS or ESM script", () => {
  const cwd = mkdtempSync(path.join(tmpdir(), "static-builds-script-suffix-"));
  const env = { PATH: process.env.PATH };
  try {
    const git = (args: string[]) =>
      spawnSync("git", args, { cwd, encoding: "utf-8", env });
    const script = "check-typescript-scripts.ts";
    const allowlist = path.join(cwd, "typescript-script-allowlist.json");
    copyFileSync(
      new URL("../scripts/check-typescript-scripts.ts", import.meta.url),
      path.join(cwd, script)
    );
    copyFileSync(
      new URL("../scripts/typescript-script-allowlist.json", import.meta.url),
      allowlist
    );
    const run = () =>
      spawnSync(process.execPath, [script], { cwd, encoding: "utf-8", env });
    const initialized = git(["init", "--quiet"]);
    strictEqual(initialized.status, 0, initialized.stderr);
    strictEqual(run().status, 0);
    writeFileSync(path.join(cwd, "host adapter.cjs"), "");
    writeFileSync(path.join(cwd, "new.mjs"), "");
    const staged = git(["add", "--", "host adapter.cjs"]);
    strictEqual(staged.status, 0, staged.stderr);
    const rejected = run();
    strictEqual(rejected.status, 1);
    deepStrictEqual(
      rejected.stderr
        .split("\n")
        .filter(Boolean)
        .map((line) => line.split(":")[0])
        .toSorted(),
      ['"host adapter.cjs"', '"new.mjs"']
    );
    writeFileSync(
      allowlist,
      '{"host adapter.cjs":"The host loads CommonJS adapters."}'
    );
    const remaining = run();
    strictEqual(remaining.status, 1);
    strictEqual(remaining.stderr.split(":")[0], '"new.mjs"');
    rmSync(path.join(cwd, "new.mjs"));
    strictEqual(run().status, 0);
    writeFileSync(allowlist, '{"host adapter.cjs":" "}');
    const undocumented = run();
    strictEqual(undocumented.status, 1);
    strictEqual(undocumented.stderr.includes("nonempty reasons"), true);
  } finally {
    rmSync(cwd, { force: true, recursive: true });
  }
});
