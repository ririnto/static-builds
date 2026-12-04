import { deepStrictEqual, strictEqual } from "node:assert/strict";
import { execFileSync, spawnSync } from "node:child_process";
import * as fs from "node:fs";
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
  const rule = "docs/no-box-drawing";
  const { markdown: errors = [] } = lint({
    config: { default: false, [rule]: true },
    customRules: [noBoxDrawing],
    strings: { markdown }
  });
  const [finding, ...otherFindings] = errors;
  deepStrictEqual(finding?.errorRange, [4, 1]);
  deepStrictEqual(
    [finding?.lineNumber, finding?.ruleNames, finding?.fixInfo, otherFindings],
    [4, [rule], null, []]
  );
});

await test("checks em dashes through the repository's existing rule", () => {
  const cases = [
    "Read the guide \u2014 then run the check.\n",
    "Read the guide, then run the check.\n",
    "# A heading \u2014 an example\n",
    '> A quoted \u2014 phrase.\n\n"An exact \u2014 quotation."\n',
    "Use `input \u2014 output` here.\n",
    "Use <code>input \u2014 output</code> here.\n",
    "```text\nInput \u2014 output\n```\n",
    "Use [the guide](https://example.org/a\u2014b).\n",
    "\u2014 outside quotes.\n\n> [!NOTE]\n> Alert \u2014 text.\n",
    "| Header |\n| --- |\n| A \u2014 value |\n"
  ];
  const result = spawnSync(
    "pnpm",
    ["check:markdownlint-cli2", "--no-globs", "-"],
    { encoding: "utf-8", input: cases.join("\n") }
  );
  strictEqual(result.error, undefined);
  strictEqual(result.status, 1, result.stderr);
  const diagnostic = /^stdin:(?<line>\d+) error docs\/no-em-dash /gmu;
  const lines = Array.from(result.stderr.matchAll(diagnostic), (match) =>
    Number(match.groups?.line)
  );
  deepStrictEqual(lines, [1, 5, 7, 9, 21, 24, 28], result.stderr);
});

await test("reports sentence and clause joins without rewriting Markdown", () => {
  const dir = new URL("fixtures/prose-format/", import.meta.url);
  const read = (name: string) => fs.readFileSync(new URL(name, dir), "utf-8");
  const invalid = read("invalid.md.txt");
  const rule = "docs/prose-format";
  const { invalid: errors = [], valid } = lint({
    config: { default: false, [rule]: true },
    customRules: [proseFormat],
    strings: { invalid, valid: read("valid.md.txt") }
  });
  deepStrictEqual(valid, []);
  deepStrictEqual(
    errors.map((entry) => entry.lineNumber),
    [1, 3, 5, 7, 9, 12, 14, 16]
  );
  const sentence = "Put each sentence on its own source line.";
  const clause = "Do not join prose with semicolons.";
  for (const { errorDetail: detail, lineNumber: line, ruleNames } of errors) {
    strictEqual(detail, line === 7 || line === 16 ? clause : sentence);
    deepStrictEqual(ruleNames, [rule]);
  }
  strictEqual(applyFixes(invalid, errors), invalid);
});

await test("requires a reason for each CommonJS or ESM script", () => {
  using dir = fs.mkdtempDisposableSync(path.join(tmpdir(), "scripts-"));
  const local = (file: string) => path.join(dir.path, file);
  const options = { cwd: dir.path, env: { PATH: process.env.PATH } };
  const script = "check-typescript-scripts.ts";
  const allowlist = "typescript-script-allowlist.json";
  const scripts = new URL("../scripts/", import.meta.url);
  for (const file of [script, allowlist]) {
    fs.copyFileSync(new URL(file, scripts), local(file));
  }
  const git = (...args: string[]) => execFileSync("git", args, options);
  const check = (status = 0) => {
    const result = spawnSync(process.execPath, [script], {
      ...options,
      encoding: "utf-8"
    });
    strictEqual(result.error, undefined);
    strictEqual(result.status, status, result.stderr);
    return result.stderr;
  };
  const quotedPath = /^"[^"\n]+"/gmu;
  const paths = () => check(1).match(quotedPath)?.toSorted();
  git("init", "--quiet");
  check();
  for (const file of ["host adapter.cjs", "new.mjs"]) {
    fs.writeFileSync(local(file), "");
  }
  git("add", "--", "host adapter.cjs");
  deepStrictEqual(paths(), ['"host adapter.cjs"', '"new.mjs"']);
  fs.writeFileSync(
    local(allowlist),
    '{"host adapter.cjs":"The host loads CommonJS adapters."}'
  );
  deepStrictEqual(paths(), ['"new.mjs"']);
  fs.rmSync(local("new.mjs"));
  check();
  fs.writeFileSync(local(allowlist), '{"host adapter.cjs":" "}');
  strictEqual(check(1).includes("nonempty reasons"), true);
});
