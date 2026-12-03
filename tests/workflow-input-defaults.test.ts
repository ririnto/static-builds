import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { test } from "node:test";
import type { TestContext } from "node:test";

const fixture = (t: TestContext, files: Readonly<Record<string, string>>) => {
  const root = mkdtempSync(path.join(tmpdir(), "r35-"));
  t.after(() => {
    rmSync(root, { force: true, recursive: true });
  });
  for (const [name, contents] of Object.entries(files)) {
    const file = path.join(root, name);
    mkdirSync(path.dirname(file), { recursive: true });
    writeFileSync(file, contents);
  }
  return root;
};

const cli = (repository: string, status: number, ...options: string[]) => {
  const result = spawnSync(
    "pnpm",
    [
      "--silent",
      "run",
      "check:workflow-input-defaults",
      "--repository",
      repository,
      ...options
    ],
    { cwd: new URL("../", import.meta.url), encoding: "utf-8" }
  );
  assert.ifError(result.error);
  assert.equal(result.signal, null);
  assert.equal(result.status, status, result.stderr);
  return result;
};

const code = "R35/workflow-input-defaults";
const lines = (text: string) =>
  text
    .split("\n")
    .filter(Boolean)
    .map((line) => {
      const entry: unknown = JSON.parse(line);
      assert.ok(entry !== null && typeof entry === "object");
      return entry;
    });

const jsonOutput = (root: string, status: number) => {
  const { stdout, stderr } = cli(root, status, "--json");
  assert.equal(stderr, "");
  return lines(stdout);
};

const order = (rows: readonly unknown[]) =>
  rows.toSorted((a, b) => JSON.stringify(a).localeCompare(JSON.stringify(b)));

const project = (row: object) =>
  ["code", "file", "input", "reference", "line", "column"].map(
    (field): unknown => Reflect.get(row, field)
  );

const literalCases = () => {
  const file = ".github/workflows/caller.yaml";
  const controls = `jobs:
  build:
    steps:
      - {uses: actions/checkout@v6, with: {fetch-depth: 1}}
      - uses: actions/checkout@v7
        with: &unshared {FETCH-DEPTH: &unused 0, filter: "null", clean: "\${{ true }}"}
      - {uses: actions/upload-artifact@v7, with: {retention-days: 0}}
      - {uses: actions/setup-go@v7, with: {cache-dependency-path: go.mod}}
      - {uses: example/action@v1, with: {fetch-depth: 1}}
  release:
    uses: ./.github/workflows/reusable.yml
    with:
      publish: false
      fraction: 0.25
      implicit-flag: true
      implicit-count: 1
      implicit-text: custom
      midpoint: 100000000000001
      required-text: ""
  actions:
    steps:
      - {uses: aquasecurity/trivy-action@v0.36.0, with: {exit-code: 0, hide-progress: false}}
      - {uses: actions/download-artifact@v8, with: {digest-mismatch: ignore}}
      - {uses: $/.github/actions/alternate, with: {local-label: custom}}
      - {uses: $/.github/actions/fixture, with: {scientific-midpoint: 1234567890123445}}
  safe-local:
    steps:
      - {uses: actions/checkout@v7}
      - {run: echo Ready}
      - uses: ./.github/actions/fixture
        with: {LOCAL-RATE: 0.00002, local-null: custom, local-optional: "", midpoint: 100000000000000.5}
  other-checkout:
    steps:
      - {uses: actions/checkout@v7, with: {repository: example/other, ref: older}}
      - {uses: ./.github/actions/fixture, with: {LOCAL-RATE: "1E-05"}}
      - {uses: $/.github/actions/fixture@old, with: {LOCAL-RATE: "1E-05"}}
      - {uses: $/.github/actions/missing}
  invalid-call: {uses: $/.github/workflows/reusable.yml@v1, with: {publish: true}}
`;
  const manifest = `inputs:
  local-rate: {default: 1e-5}
  local-null: {default: null}
  local-optional: {}
  midpoint: {default: "100000000000001"}
  scientific-midpoint: {default: "1.23456789012345E+15"}
runs: {using: composite, steps: [{run: echo Ready, shell: sh}]}
`;
  const files = {
    [file]: controls,
    ".github/workflows/reusable.yml": `on:
  workflow_call:
    inputs:
      publish: {type: boolean, default: true}
      fraction: {type: number, default: 0.5}
      midpoint: {type: number, default: 100000000000000.5}
      implicit-flag: {type: boolean}
      implicit-count: {type: number}
      implicit-text: {type: string}
      required-text: {type: string, required: true}
jobs: {run: {steps: [{run: echo Ready}]}}
`,
    ".github/actions/fixture/action.yml": manifest,
    ".github/actions/alternate/action.yaml": manifest
      .replace("local-rate:", "local-label:")
      .replace("default: 1e-5", "default: standard")
  };
  const changes = [
    ["FETCH-DEPTH: &unused 0", "FETCH-DEPTH: &unused 1"],
    ['filter: "null"', "filter: null"],
    ["publish: false", "publish: true"],
    ["fraction: 0.25", "fraction: 0.5"],
    ["implicit-flag: true", "implicit-flag: false"],
    ["implicit-count: 1", "implicit-count: 0"],
    ["implicit-text: custom", 'implicit-text: ""'],
    ["midpoint: 100000000000001", "midpoint: 100000000000000"],
    ["digest-mismatch: ignore", "digest-mismatch: error"],
    ["LOCAL-RATE: 0.00002", 'LOCAL-RATE: "1E-05"'],
    ["local-null: custom", "local-null: null"],
    ["local-label: custom", "local-label: standard"]
  ] as const;
  const aliases = `  anchor-source:
    runs-on: ubuntu-latest
    steps: &sequence
      - &step
        &uses-key uses: &reference actions/checkout@v7
        &with-key with: &inputs
          fetch-depth: &depth 1
  alias-step:
    runs-on: ubuntu-latest
    steps:
      - *step
      - ? *uses-key
        : *reference
        ? *with-key
        : *inputs
      - uses: *reference
        with:
          fetch-depth: *depth
  alias-sequence:
    runs-on: ubuntu-latest
    steps: *sequence
`;
  let workflow = controls;
  for (const [before, after] of changes) {
    workflow = workflow.replace(before, after);
  }
  const expected = [
    ["FETCH-DEPTH", "actions/checkout@v7", 6, 26],
    ["filter", "actions/checkout@v7", 6, 50],
    ["publish", "./.github/workflows/reusable.yml", 13, 7],
    ["fraction", "./.github/workflows/reusable.yml", 14, 7],
    ["implicit-flag", "./.github/workflows/reusable.yml", 15, 7],
    ["implicit-count", "./.github/workflows/reusable.yml", 16, 7],
    ["implicit-text", "./.github/workflows/reusable.yml", 17, 7],
    ["midpoint", "./.github/workflows/reusable.yml", 18, 7],
    ["digest-mismatch", "actions/download-artifact@v8", 23, 53],
    ["local-label", "$/.github/actions/alternate", 24, 52],
    ["LOCAL-RATE", "./.github/actions/fixture", 31, 16],
    ["local-null", "./.github/actions/fixture", 31, 37],
    ["fetch-depth", "actions/checkout@v7", 45, 11],
    ["fetch-depth", "actions/checkout@v7", 49, 9],
    ["fetch-depth", "actions/checkout@v7", 53, 11],
    ["fetch-depth", "actions/checkout@v7", 56, 24],
    ["fetch-depth", "actions/checkout@v7", 59, 12]
  ];
  return { file, files, findings: workflow + aliases, expected };
};

const aliasCases = () => {
  const file = ".github/workflows/aliases.yaml";
  const files = {
    [file]: `jobs:
  source:
    steps: &steps
      - &step
        &use uses: &checkout actions/checkout@v7
        &params with: &shared
          &key clean: &value true
      - uses: actions/setup-go@v7
        with: &equal
          cache: &unused true
  callers:
    steps:
      - *step
      - ? *use
        : *checkout
        ? *params
        : *shared
      - uses: actions/setup-go@v7
        with: *shared
      - uses: actions/checkout@v7
        with:
          ? *key
          : *value
      - uses: *checkout
        with:
          clean: *value
      - uses: aquasecurity/trivy-action@v0.36.0
        with: *equal
  sequence:
    steps: *steps
  nested:
    steps:
      - uses: actions/checkout@v7
        with:
          &credentials-key persist-credentials: &enabled true
      - uses: actions/checkout@v7
        with: &nested
          clean: *enabled
          ? *credentials-key
          : *enabled
      - uses: actions/checkout@v7
        with: *nested
  key-only:
    steps:
      - uses: actions/checkout@v7
        with: &key-inputs
          ? *credentials-key
          : true
      - uses: actions/checkout@v7
        with: *key-inputs
  outside:
    steps:
      - uses: actions/checkout@v7
        with: &outside-inputs
          clean: true
      - uses: actions/checkout@v7
        with: *outside-inputs
    env: *outside-inputs
  unequal:
    steps:
      - uses: actions/checkout@v7
        with: &unequal-inputs
          clean: true
      - uses: actions/setup-go@v7
        with: *unequal-inputs
`
  };
  const location = (line: number, column: number) => ({ file, line, column });
  const anchor = (
    name: string,
    definition: [number, number],
    ...uses: [number, number][]
  ) => ({
    name,
    definition: location(...definition),
    uses: uses.map(([line, column]) => location(line, column))
  });
  const params = anchor("params", [6, 9], [16, 11]);
  const steps = anchor("steps", [3, 12], [30, 12]);
  const step = anchor("step", [4, 9], [13, 9]);
  const shared = anchor("shared", [6, 23], [17, 11], [19, 15]);
  const key = anchor("key", [7, 11], [22, 13]);
  const value = anchor("value", [7, 23], [23, 13], [26, 18]);
  const equal = anchor("equal", [9, 15], [28, 15]);
  const unused = anchor("unused", [10, 18]);
  const credentialsKey = anchor(
    "credentials-key",
    [35, 11],
    [39, 13],
    [47, 13]
  );
  const enabled = anchor("enabled", [35, 49], [38, 18], [40, 13]);
  const nested = anchor("nested", [37, 15], [42, 15]);
  const keyInputs = anchor("key-inputs", [46, 15], [50, 15]);
  const outside = anchor("outside-inputs", [54, 15], [57, 15], [58, 10]);
  const unequal = anchor("unequal-inputs", [62, 15], [65, 15]);
  const checkout = "actions/checkout@v7";
  const setupGo = "actions/setup-go@v7";
  const trivy = "aquasecurity/trivy-action@v0.36.0";
  const checkoutOnly = [checkout];
  const checkoutAndGo = [checkout, setupGo];
  const goAndTrivy = [setupGo, trivy];
  const stepInputs = [params, step, shared, key, value];
  const sequenceInputs = [params, steps, step, shared, key, value];
  const nestedCredentials = [nested, credentialsKey, enabled];
  const credential = "persist-credentials";
  const rows = [
    [7, 16, "clean", checkout, "hand-edit", sequenceInputs, checkoutAndGo],
    [10, 11, "cache", setupGo, "omit", [steps, equal, unused], goAndTrivy],
    [13, 9, "clean", checkout, "detach", stepInputs, checkoutAndGo],
    [
      17,
      11,
      "clean",
      checkout,
      "detach",
      [params, shared, key, value],
      checkoutAndGo
    ],
    [23, 13, "clean", checkout, "hand-edit", [key, value], checkoutOnly],
    [26, 18, "clean", checkout, "hand-edit", [value], checkoutOnly],
    [28, 15, "cache", trivy, "detach", [equal], goAndTrivy],
    [30, 12, "clean", checkout, "detach", sequenceInputs, checkoutAndGo],
    [30, 12, "cache", setupGo, "detach", [steps, equal], goAndTrivy],
    [
      35,
      28,
      credential,
      checkout,
      "hand-edit",
      [credentialsKey, enabled],
      checkoutOnly
    ],
    [38, 18, "clean", checkout, "hand-edit", [nested, enabled], checkoutOnly],
    [
      40,
      13,
      credential,
      checkout,
      "hand-edit",
      nestedCredentials,
      checkoutOnly
    ],
    [42, 15, "clean", checkout, "hand-edit", [nested, enabled], checkoutOnly],
    [
      42,
      15,
      credential,
      checkout,
      "hand-edit",
      nestedCredentials,
      checkoutOnly
    ],
    [
      47,
      13,
      credential,
      checkout,
      "hand-edit",
      [keyInputs, credentialsKey],
      checkoutOnly
    ],
    [
      50,
      15,
      credential,
      checkout,
      "detach",
      [keyInputs, credentialsKey],
      checkoutOnly
    ],
    [55, 11, "clean", checkout, "hand-edit", [outside], checkoutOnly],
    [57, 15, "clean", checkout, "detach", [outside], checkoutOnly],
    [63, 11, "clean", checkout, "hand-edit", [unequal], checkoutAndGo]
  ] as const;
  const expected = rows.map(
    ([line, column, input, reference, advice, anchors, actions]) => ({
      code,
      file,
      line,
      column,
      input,
      reference,
      advice,
      actions,
      anchors
    })
  );
  return { file, files, expected };
};

const unavailable = ".github/workflows/unavailable.yaml";
const review = ".github/workflows/local.yaml";
const local = "{uses: ./local, with: {label: standard}}";
const manifest = "inputs: {label: {default: standard}}\n";
const unavailableFiles = {
  [unavailable]: `jobs:
  external: {steps: [{uses: example/action@v1, with: {label: standard}}]}
  unreadable: {steps: [{uses: ./unreadable, with: {label: standard}}]}
`,
  "unreadable/action.yaml": "inputs: [\n"
};
const reviewFiles = {
  [review]: `jobs:
  checkout: {steps: [{uses: actions/checkout@v7, with: {repository: example/other}}, ${local}]}
  ref: {steps: [{uses: actions/checkout@v7, with: {ref: other}}, ${local}]}
  write: {steps: [{run: echo replacement > local/action.yaml}, ${local}]}
  script: {steps: [{run: ./unreadable.sh}, ${local}]}
  dual: {steps: [{uses: ./dual, with: {label: standard}}]}
`,
  "local/action.yaml": manifest,
  "dual/action.yml": manifest,
  "dual/action.yaml": manifest
};
const unavailableRows = [
  [
    2,
    29,
    "example/action@v1",
    "No approved metadata for this external reference"
  ],
  [3, 31, "./unreadable", "Local input metadata is unavailable"]
] as const;
const localRows = [
  [2, 93, "./local", "Earlier checkout can change workspace contents"],
  [3, 73, "./local", "Earlier checkout can change workspace contents"],
  [4, 71, "./local", "Earlier script can change workspace contents"],
  [5, 51, "./local", "Earlier script can change workspace contents"],
  [6, 25, "./dual", "Directory has both action.yml and action.yaml"]
] as const;

const reviewsFor = (
  file: string,
  rows: readonly (readonly [number, number, string, string])[]
) =>
  rows.map(([line, column, reference, reason]) => ({
    kind: "left-to-review",
    file,
    line,
    column,
    reference,
    reason
  }));

await test("R35 lists contextual defaults and unsafe calls without findings", (t) => {
  const root = fixture(t, { ...unavailableFiles, ...reviewFiles });
  assert.deepEqual(jsonOutput(root, 0), []);
  const { stdout, stderr } = cli(root, 0, "--list");
  assert.equal(stderr, "");
  const entries = lines(stdout);
  const reviews = entries.filter(
    (row) => "kind" in row && row.kind === "left-to-review"
  );
  const contextual = entries.filter(
    (row) => "kind" in row && row.kind === "context-dependent"
  );
  assert.deepEqual(reviews, [
    ...reviewsFor(review, localRows),
    ...reviewsFor(unavailable, unavailableRows)
  ]);
  assert.equal(entries.length, 30);
  assert.equal(contextual.length, 23);
  assert.ok(
    contextual.some(
      (row) =>
        "reference" in row &&
        row.reference === "actions/setup-go@v7" &&
        "input" in row &&
        row.input === "cache-dependency-path" &&
        "condition" in row &&
        typeof row.condition === "string" &&
        row.condition.trim().length > 0
    )
  );
});

const continuationCases = () => {
  const file = ".github/workflows/z-control.yaml";
  const files = {
    ".github/workflows/empty.yaml": "",
    ".github/workflows/comments-only.yaml": "# no workflow\n",
    ".github/workflows/no-jobs.yaml": "name: No jobs\n",
    ".github/workflows/no-steps.yaml":
      "jobs: {absent: {runs-on: ubuntu-latest}}\n",
    [file]:
      "jobs:\n  check:\n    steps:\n      - uses: actions/setup-go@v7\n        with:\n          cache: true\n"
  };
  const reference = "actions/setup-go@v7";
  const row = {
    file,
    line: 6,
    column: 11,
    input: "cache",
    reference,
    advice: "omit",
    actions: [reference],
    anchors: []
  };
  return { file, files, expected: { code, ...row } };
};

await test("R35 reports literal, alias, and sorted continuation findings with CLI streams", (t) => {
  const literal = literalCases();
  const alias = aliasCases();
  const continuation = continuationCases();
  assert.deepEqual(jsonOutput(fixture(t, literal.files), 0), []);
  const root = fixture(t, {
    ...literal.files,
    [literal.file]: literal.findings,
    ...alias.files,
    ...continuation.files
  });
  const findings = jsonOutput(root, 1);
  const at = (file: string) =>
    findings.filter((entry) => "file" in entry && entry.file === file);
  assert.deepEqual(
    order(at(literal.file).map(project)),
    order(literal.expected.map((row) => [code, literal.file, ...row]))
  );
  assert.deepEqual(order(at(alias.file)), order(alias.expected));
  assert.deepEqual(at(continuation.file), [continuation.expected]);
  const count = literal.expected.length + alias.expected.length + 1;
  assert.equal(findings.length, count);
  const plain = cli(root, 1);
  assert.equal(plain.stdout, "");
  const diagnostics = plain.stderr.trimEnd().split("\n");
  assert.equal(diagnostics.length, count);
  assert.ok(
    diagnostics.includes(
      `${alias.file}:26:18: ${code}: "clean" for "actions/checkout@v7" equals the default. Hand edit "clean" and preserve its alias references. &value is defined at ${alias.file}:7:23 and used at ${alias.file}:23:13, ${alias.file}:26:18.`
    )
  );
  assert.equal(
    diagnostics.at(-1),
    `${continuation.file}:6:11: ${code}: "cache" for "actions/setup-go@v7" equals the default. Omit "cache".`
  );
});
