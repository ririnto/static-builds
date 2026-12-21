import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { mkdtempDisposableSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { test } from "node:test";
import { fileURLToPath } from "node:url";

const blank = "style-blank-lines(no-blank-lines-in-functions)";
const noVoid = "eslint(no-void)";
const spacing = "style-spacing(sibling-test-spacing)";
const unresolvedRunner = [
  "typescript(no-unsafe-call)",
  "typescript(no-unsafe-member-access)"
];

const check = (
  source: string,
  expected: [string, number][],
  ...otherDiagnostics: string[]
) => {
  using directory = mkdtempDisposableSync(path.join(tmpdir(), "spacing-"));
  const fixture = path.join(directory.path, "fixture.test.ts");
  const root = fileURLToPath(new URL("../", import.meta.url));
  writeFileSync(
    path.join(directory.path, "package.json"),
    JSON.stringify({ private: true, type: "module" })
  );
  writeFileSync(
    path.join(directory.path, "tsconfig.json"),
    JSON.stringify({
      extends: path.join(root, "tsconfig.json"),
      compilerOptions: { types: [path.join(root, "node_modules/@types/node")] },
      include: ["*.ts"]
    })
  );
  writeFileSync(fixture, source);
  const {
    error,
    stdout,
    stderr,
    status: exit
  } = spawnSync(
    "pnpm",
    [
      "--silent",
      "check:ultracite",
      "--format=json",
      "--config",
      path.join(root, "oxlint.config.ts"),
      fixture
    ],
    { cwd: root, encoding: "utf-8" }
  );
  assert.ifError(error);
  assert.equal(exit, expected.length === 0 ? 0 : 1, stdout + stderr);
  const report: unknown = JSON.parse(stdout.slice(stdout.indexOf("\n{") + 1));
  assert.ok(
    report !== null &&
      typeof report === "object" &&
      "diagnostics" in report &&
      Array.isArray(report.diagnostics)
  );
  const diagnostics: unknown[] = report.diagnostics;
  const findings = diagnostics.filter((item) => {
    assert.ok(
      item !== null &&
        typeof item === "object" &&
        "code" in item &&
        typeof item.code === "string",
      stdout
    );
    return !otherDiagnostics.includes(item.code);
  });
  assert.equal(findings.length, expected.length, JSON.stringify(findings));
  for (const [code, line] of expected) {
    assert.partialDeepStrictEqual(findings, [
      { code, labels: [{ span: { line } }], severity: "error" }
    ]);
  }
};

await test("protects nested directives, template text and block comments", () => {
  check(
    `export const outer = (suffix: string) => {
  const inner = () => {
    "use server";

    const text = \`first

last\`;
    /* comment

       continued */
    return [text, suffix];
  };
  return inner();
};
`,
    []
  );
});

await test("accepts spaced Node registrations and preserves intervening comments", () => {
  check(
    `import run, { after, beforeEach } from "node:test";

await run.suite("suite", () => {
  beforeEach(() => {});

  void run("one");
  // The next test needs a separate fixture.
  void run("two");

  after(() => {});
});

await run("outside");
`,
    [
      [noVoid, 6],
      [noVoid, 8]
    ]
  );
});

await test("checks awaited Node suites, hooks and default test imports", () => {
  check(
    `import run, { before, suite as group, test as item } from "node:test";

await group("suite", { concurrency: 2 }, async () => {
  before(() => {});
  await item("one");

  void run.skip("two");
  void run.todo("three");
});
await run("outside");
`,
    [
      [spacing, 5],
      [spacing, 8],
      [spacing, 10],
      [noVoid, 7],
      [noVoid, 8]
    ]
  );
});

await test("resolves named and namespace imports through static chains and TypeScript wrappers", () => {
  check(
    `import * as jest from "@jest/globals";
import { test as check } from "bun:test";
import { describe as group, it as run } from "vitest";

(group as typeof group)("suite", (() => {
  (run!["sequential"] as typeof run)("one", work);

  jest.test.concurrent["each"]([1])("two", work);
  check[\`only\`]("three", work);
  // Preserve the comment with this registration.
  run.skip("four", work);
  (jest.afterEach satisfies typeof jest.afterEach)(cleanup);
  jest.test.each\`label\`("tagged", work);
}) satisfies () => void);
`,
    [
      [spacing, 9],
      [spacing, 12],
      [spacing, 13]
    ],
    ...unresolvedRunner,
    "typescript(dot-notation)",
    "typescript(no-non-null-assertion)",
    "typescript(no-unnecessary-type-assertion)",
    "typescript(TS2307)",
    "typescript(TS2304)"
  );
});

await test("rejects unproven registrations and keeps test callbacks separate from suites", () => {
  check(
    `import { describe, test } from "vitest";
import { it } from "other";
import type { beforeEach } from "bun:test";

describe("suite", (test) => {
  test("shadow", work);
  test("shadow", work);
});

test("ordinary", () => {
  test("first", work);
  test("second", work);

  test("third", work);
});
it("unrelated", work);
test[modifier]("dynamic", work);
test("real", work);
beforeEach(setup);
test("last", work);
`,
    [[blank, 13]],
    ...unresolvedRunner,
    "eslint(no-shadow)",
    "eslint(no-unused-vars)",
    "typescript(TS2307)",
    "typescript(TS2304)",
    "typescript(TS7006)",
    "typescript(TS1361)",
    "typescript(TS2552)"
  );
});

await test("reports each physical blank once and rejects extra sibling lines", () => {
  check(
    `import assert from "node:assert/strict";
import { describe, it } from "node:test";

await describe("suite", () => {
  void it("first", () => {
    const label = "first";

    assert.equal(label.length, 5);
  });


  void it("second");
});
`.replaceAll("\n", "\r\n"),
    [
      [blank, 7],
      [spacing, 12],
      [noVoid, 5],
      [noVoid, 12]
    ]
  );
});
