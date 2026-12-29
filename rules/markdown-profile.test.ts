import { deepStrictEqual, strictEqual } from "node:assert/strict";
import { readFileSync } from "node:fs";
import { suite, test } from "node:test";

import { applyFixes } from "markdownlint";
import { main as markdownlintCli2 } from "markdownlint-cli2";
import { lint } from "markdownlint/sync";

import noBoxDrawing from "./no-box-drawing.ts";
import noRelativeSkillLinks from "./no-relative-skill-links.ts";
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

const emDashCases = [
  [
    "reports em dashes in paragraph text",
    "# Example\n\nRead the guide \u2014 then run the check.\n",
    [3]
  ],
  [
    "accepts paragraph text without an em dash",
    "# Example\n\nRead the guide, then run the check.\n",
    []
  ],
  ["reports em dashes in headings", "# A heading \u2014 an example\n", [1]],
  [
    "reports em dashes in block quotes",
    "# Example\n\n> A quoted \u2014 phrase.\n",
    [3]
  ],
  [
    "reports em dashes inside quotation marks",
    '# Example\n\n"An exact \u2014 quotation."\n',
    [3]
  ],
  [
    "allows em dashes in inline code spans",
    "# Example\n\nUse `input \u2014 output` here.\n",
    []
  ],
  [
    "allows em dashes in inline HTML code",
    "# Example\n\nUse <code>input \u2014 output</code> here.\n",
    []
  ],
  [
    "allows em dashes in fenced code blocks",
    "# Example\n\n```text\nInput \u2014 output\n```\n",
    []
  ],
  [
    "allows em dashes in link destinations",
    "# Example\n\nUse [the guide](https://example.org/a\u2014b).\n",
    []
  ],
  [
    "reports em dashes in alerts",
    "# Example\n\n\u2014 outside quotes.\n\n> [!NOTE]\n> Alert \u2014 text.\n",
    [3, 6]
  ],
  [
    "reports em dashes in table cells",
    "# Example\n\n| Header |\n| --- |\n| A \u2014 value |\n",
    [5]
  ]
] as const;

await suite("docs/no-em-dash", { concurrency: 2 }, async () => {
  const tests = emDashCases.map(async ([name, markdown, expectedLines]) => {
    await test(name, async () => {
      const errors: string[] = [];
      const status = await markdownlintCli2({
        logError: (message) => {
          errors.push(message);
        },
        noGlobs: true,
        nonFileContents: { stdin: markdown }
      });
      const stderr = errors.join("\n");
      const diagnostic = /^stdin:(?<line>\d+) error docs\/no-em-dash /gmu;
      const lines = Array.from(stderr.matchAll(diagnostic), (entry) =>
        Number(entry.groups?.line)
      );
      deepStrictEqual(lines, expectedLines, stderr);
      strictEqual(status, expectedLines.length === 0 ? 0 : 1, stderr);
    });
  });
  await Promise.all(tests);
});

await test("reports visible relative skill links with their source ranges", () => {
  const markdown = [
    "\u{1F600} [inline](<./guide/SKILL.md>)",
    "",
    "[first][ref] [ignored](./example.md) [second](./SKILL.md#details)",
    "",
    "[ref]: ./guide/SKILL.md?source=ref",
    "",
    "[encoded](./guide/%53KILL%2emd) [encoded slash](./guide%2FSKILL.md)",
    String.raw`[escaped](./guide/SKILL\.md) \[literal](./SKILL.md)`,
    "",
    'Quoted "[guide](./SKILL.md)" then [visible](./SKILL.md).',
    "[continued](<./guide/SKILL.md>)",
    "",
    "> [quotation](./SKILL.md)",
    "",
    "> [!NOTE]",
    "> See [alert](./guide/SKILL.md).",
    ">",
    "> > [nested quotation](./SKILL.md)",
    "",
    "`[inline code](./SKILL.md)`",
    "",
    "```md",
    "[fenced code](./SKILL.md)",
    "```",
    "",
    "[absolute](/guide/SKILL.md) [URL](https://example.org/SKILL.md)",
    ""
  ].join("\n");
  const rule = "docs/no-relative-skill-links";
  const { markdown: errors = [] } = lint({
    config: { default: false, [rule]: true },
    customRules: [noRelativeSkillLinks],
    strings: { markdown }
  });
  deepStrictEqual(
    errors.map(({ errorRange, lineNumber }) => [lineNumber, errorRange]),
    [
      [1, [13, 18]],
      [3, [47, 18]],
      [5, [8, 27]],
      [7, [11, 20]],
      [10, [45, 10]],
      [11, [13, 18]],
      [16, [15, 16]]
    ]
  );
});

await test("reports sentence and clause joins without rewriting Markdown", () => {
  const dir = new URL("fixtures/prose-format/", import.meta.url);
  const read = (name: string) => readFileSync(new URL(name, dir), "utf-8");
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
