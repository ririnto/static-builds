import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { test } from "node:test";
import type { TestContext } from "node:test";

import { inspectWorkflows } from "../rules/workflow-input-defaults.ts";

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
  assert.equal(result.status, status, result.stderr);
  return result;
};

const order = (entries: readonly object[]) =>
  entries.map((entry) => JSON.stringify(entry)).toSorted();

await test("R35 reports only literals equal to declared defaults for the exact reference", (t) => {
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
  const repository = fixture(t, {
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
  });
  assert.deepEqual([...inspectWorkflows(repository)], []);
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
  writeFileSync(path.join(repository, file), workflow + aliases);
  const diagnostics = [...inspectWorkflows(repository)].map((entry) => {
    assert.ok(!("kind" in entry));
    assert.equal(entry.file, file);
    return JSON.stringify([
      entry.input,
      entry.reference,
      entry.line,
      entry.column
    ]);
  });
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
  assert.equal(diagnostics.length, expected.length);
  assert.deepEqual(
    new Set(diagnostics),
    new Set(expected.map((row) => JSON.stringify(row)))
  );
});

await test("R35 traces shared YAML definitions and advises edits at the caller", (t) => {
  const file = ".github/workflows/aliases.yaml";
  const repository = fixture(t, {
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
  });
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
  const checkoutAction = "actions/checkout@v7";
  const setupGo = "actions/setup-go@v7";
  const trivy = "aquasecurity/trivy-action@v0.36.0";
  const checkoutAndGo = [checkoutAction, setupGo];
  const goAndTrivy = [setupGo, trivy];
  const clean = (
    line: number,
    column: number,
    advice: string,
    anchors: object[],
    actions = [checkoutAction]
  ) => ({
    ...location(line, column),
    input: "clean",
    reference: checkoutAction,
    advice,
    actions,
    anchors
  });
  const credentials = (
    line: number,
    column: number,
    advice: string,
    anchors: object[]
  ) => ({
    ...clean(line, column, advice, anchors),
    input: "persist-credentials"
  });
  const cache = (
    line: number,
    column: number,
    advice: string,
    anchors: object[],
    reference = setupGo
  ) => ({
    ...location(line, column),
    input: "cache",
    reference,
    advice,
    actions: goAndTrivy,
    anchors
  });
  const stepInputs = [params, step, shared, key, value];
  const sequenceInputs = [params, steps, step, shared, key, value];
  const nestedCredentials = [nested, credentialsKey, enabled];
  const expected = [
    clean(7, 16, "hand-edit", sequenceInputs, checkoutAndGo),
    cache(10, 11, "omit", [steps, equal, unused]),
    clean(13, 9, "detach", stepInputs, checkoutAndGo),
    clean(17, 11, "detach", [params, shared, key, value], checkoutAndGo),
    clean(23, 13, "hand-edit", [key, value]),
    clean(26, 18, "hand-edit", [value]),
    cache(28, 15, "detach", [equal], trivy),
    clean(30, 12, "detach", sequenceInputs, checkoutAndGo),
    cache(30, 12, "detach", [steps, equal]),
    credentials(35, 28, "hand-edit", [credentialsKey, enabled]),
    clean(38, 18, "hand-edit", [nested, enabled]),
    credentials(40, 13, "hand-edit", nestedCredentials),
    clean(42, 15, "hand-edit", [nested, enabled]),
    credentials(42, 15, "hand-edit", nestedCredentials),
    credentials(47, 13, "hand-edit", [keyInputs, credentialsKey]),
    credentials(50, 15, "detach", [keyInputs, credentialsKey]),
    clean(55, 11, "hand-edit", [outside]),
    clean(57, 15, "detach", [outside]),
    clean(63, 11, "hand-edit", [unequal], checkoutAndGo)
  ];
  const actual = [...inspectWorkflows(repository)];
  assert.deepEqual(order(actual), order(expected));
});

await test("R35 lists contextual defaults and calls lacking safe metadata", (t) => {
  const file = ".github/workflows/review.yaml";
  const local = "{uses: ./local, with: {label: standard}}";
  const manifest = "inputs: {label: {default: standard}}\n";
  const repository = fixture(t, {
    [file]: `jobs:
  external: {steps: [{uses: example/action@v1, with: {label: standard}}]}
  unreadable: {steps: [{uses: ./unreadable, with: {label: standard}}]}
  checkout: {steps: [{uses: actions/checkout@v7, with: {repository: example/other}}, ${local}]}
  ref: {steps: [{uses: actions/checkout@v7, with: {ref: other}}, ${local}]}
  write: {steps: [{run: echo replacement > local/action.yaml}, ${local}]}
  script: {steps: [{run: ./unreadable.sh}, ${local}]}
  dual: {steps: [{uses: ./dual, with: {label: standard}}]}
`,
    "unreadable/action.yaml": "inputs: [\n",
    "local/action.yaml": manifest,
    "dual/action.yml": manifest,
    "dual/action.yaml": manifest
  });
  assert.deepEqual([...inspectWorkflows(repository)], []);
  const entries = [...inspectWorkflows(repository, "list")];
  const contextual = entries.filter(
    (entry) => "kind" in entry && entry.kind === "context-dependent"
  );
  assert.equal(contextual.length, 23);
  assert.ok(
    contextual.some(
      ({ reference, input, condition }) =>
        reference === "actions/setup-go@v7" &&
        input === "cache-dependency-path" &&
        condition.trim().length > 0
    )
  );
  assert.deepEqual(
    entries
      .filter((entry) => "kind" in entry && entry.kind === "left-to-review")
      .map((entry) => [entry.file, entry.line, entry.reference, entry.reason]),
    [
      [
        file,
        2,
        "example/action@v1",
        "No approved metadata for this external reference"
      ],
      [file, 3, "./unreadable", "Local input metadata is unavailable"],
      [file, 4, "./local", "Earlier checkout can change workspace contents"],
      [file, 5, "./local", "Earlier checkout can change workspace contents"],
      [file, 6, "./local", "Earlier script can change workspace contents"],
      [file, 7, "./local", "Earlier script can change workspace contents"],
      [file, 8, "./dual", "Directory has both action.yml and action.yaml"]
    ]
  );
});

await test("R35 skips files without invocations and preserves CLI streams, status, and positions", (t) => {
  const file = ".github/workflows/z-control.yaml";
  const repository = fixture(t, {
    ".github/workflows/empty.yaml": "",
    ".github/workflows/comments-only.yaml": "# no workflow\n",
    ".github/workflows/no-jobs.yaml": "name: No jobs\n",
    ".github/workflows/no-steps.yaml":
      "jobs: {absent: {runs-on: ubuntu-latest}}\n",
    [file]:
      "jobs:\n  check:\n    steps:\n      - uses: actions/setup-go@v7\n        with:\n          cache: true\n"
  });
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
  assert.deepEqual([...inspectWorkflows(repository)], [row]);
  const json = cli(repository, 1, "--json");
  assert.equal(
    json.stdout,
    `${JSON.stringify({ code: "R35/workflow-input-defaults", ...row })}\n`
  );
  assert.equal(json.stderr, "");
  const plain = cli(repository, 1);
  assert.equal(plain.stdout, "");
  assert.equal(
    plain.stderr,
    `${file}:6:11: R35/workflow-input-defaults: "cache" for "${reference}" equals the default. Omit "cache".\n`
  );
  const list = cli(repository, 0, "--list");
  const entries = [...inspectWorkflows(repository, "list")];
  assert.equal(
    list.stdout,
    entries.map((entry) => `${JSON.stringify(entry)}\n`).join("")
  );
  assert.equal(list.stderr, "");
});
