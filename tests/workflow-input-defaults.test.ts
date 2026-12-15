import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { once } from "node:events";
import { mkdirSync, mkdtempDisposableSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { text } from "node:stream/consumers";
import { suite, test } from "node:test";

type Files = Readonly<Record<string, string>>;

const cli = async (files: Files, status: number, ...options: string[]) => {
  using repository = mkdtempDisposableSync(path.join(tmpdir(), "r35-"));
  for (const [name, contents] of Object.entries(files)) {
    const file = path.join(repository.path, name);
    mkdirSync(path.dirname(file), { recursive: true });
    writeFileSync(file, contents);
  }
  const child = spawn(
    "pnpm",
    [
      "--silent",
      "check:workflow-input-defaults",
      "--repository",
      repository.path,
      ...options
    ],
    { cwd: new URL("../", import.meta.url), stdio: ["ignore", "pipe", "pipe"] }
  );
  const [stdout, stderr] = await Promise.all([
    text(child.stdout),
    text(child.stderr),
    once(child, "close")
  ]);
  assert.equal(child.signalCode, null);
  assert.equal(child.exitCode, status, stderr);
  return { stdout, stderr };
};

const code = "R35/workflow-input-defaults";

const jsonOutput = async (
  files: Files,
  status: number,
  mode: "--json" | "--list" = "--json"
) => {
  const { stdout, stderr } = await cli(files, status, mode);
  assert.equal(stderr, "");
  return stdout
    .split("\n")
    .filter(Boolean)
    .map((line) => {
      const entry: unknown = JSON.parse(line);
      assert.ok(
        entry !== null && typeof entry === "object" && !Array.isArray(entry)
      );
      return entry;
    });
};

const project = (row: object) =>
  ["code", "file", "input", "reference", "line", "column"].map(
    (field): unknown => Reflect.get(row, field)
  );

const literalWorkflow = (redundant: boolean) => {
  const value = (control: string, defaultValue: string) =>
    redundant ? defaultValue : control;
  return `jobs:
  build:
    steps:
      - {uses: actions/checkout@v6, with: {fetch-depth: 1}}
      - uses: actions/checkout@v7
        with: &unshared {FETCH-DEPTH: &unused ${value("0", "1")}, filter: ${value('"null"', "null")}, clean: "\${{ true }}"}
      - {uses: actions/upload-artifact@v7, with: {retention-days: 0}}
      - {uses: actions/setup-go@v7, with: {cache-dependency-path: go.mod}}
      - {uses: example/action@v1, with: {fetch-depth: 1}}
  release:
    uses: ./.github/workflows/reusable.yml
    with:
      publish: ${value("false", "true")}
      fraction: ${value("0.25", "0.5")}
      implicit-flag: ${value("true", "false")}
      implicit-count: ${value("1", "0")}
      implicit-text: ${value("custom", '""')}
      midpoint: ${value("100000000000001", "100000000000000")}
      required-text: ""
  actions:
    steps:
      - {uses: aquasecurity/trivy-action@v0.36.0, with: {exit-code: 0, hide-progress: false}}
      - {uses: actions/download-artifact@v8, with: {digest-mismatch: ${value("ignore", "error")}}}
      - {uses: $/.github/actions/alternate, with: {local-label: ${value("custom", "standard")}}}
      - {uses: $/.github/actions/fixture, with: {scientific-midpoint: 1234567890123445}}
  safe-local:
    steps:
      - {uses: actions/checkout@v7}
      - {run: echo Ready}
      - uses: ./.github/actions/fixture
        with: {LOCAL-RATE: ${value("0.00002", '"1E-05"')}, local-null: ${value("custom", "null")}, local-optional: "", midpoint: 100000000000000.5}
  other-checkout:
    steps:
      - {uses: actions/checkout@v7, with: {repository: example/other, ref: older}}
      - {uses: ./.github/actions/fixture, with: {LOCAL-RATE: "1E-05"}}
      - {uses: $/.github/actions/fixture@old, with: {LOCAL-RATE: "1E-05"}}
      - {uses: $/.github/actions/missing}
  invalid-call: {uses: $/.github/workflows/reusable.yml@v1, with: {publish: true}}
`;
};

const literalCases = () => {
  const file = ".github/workflows/caller.yaml";
  const manifest = `inputs:
  local-rate: {default: 1e-5}
  local-null: {default: null}
  local-optional: {}
  midpoint: {default: "100000000000001"}
  scientific-midpoint: {default: "1.23456789012345E+15"}
runs: {using: composite, steps: [{run: echo Ready, shell: sh}]}
`;
  const files = {
    [file]: literalWorkflow(false),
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
  return { file, files, findings: literalWorkflow(true) + aliases, expected };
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
  const finding = (
    point: [number, number],
    input: string,
    advice: string,
    anchors: ReturnType<typeof anchor>[],
    actions = checkoutOnly,
    reference = checkout
  ) => ({
    code,
    ...location(...point),
    input,
    reference,
    advice,
    actions,
    anchors
  });
  const edit = "hand-edit";
  const detach = "detach";
  const expected = [
    finding([7, 16], "clean", edit, sequenceInputs, checkoutAndGo),
    finding(
      [10, 11],
      "cache",
      "omit",
      [steps, equal, unused],
      goAndTrivy,
      setupGo
    ),
    finding([13, 9], "clean", detach, stepInputs, checkoutAndGo),
    finding(
      [17, 11],
      "clean",
      detach,
      [params, shared, key, value],
      checkoutAndGo
    ),
    finding([23, 13], "clean", edit, [key, value]),
    finding([26, 18], "clean", edit, [value]),
    finding([28, 15], "cache", detach, [equal], goAndTrivy, trivy),
    finding([30, 12], "clean", detach, sequenceInputs, checkoutAndGo),
    finding([30, 12], "cache", detach, [steps, equal], goAndTrivy, setupGo),
    finding([35, 28], credential, edit, [credentialsKey, enabled]),
    finding([38, 18], "clean", edit, [nested, enabled]),
    finding([40, 13], credential, edit, nestedCredentials),
    finding([42, 15], "clean", edit, [nested, enabled]),
    finding([42, 15], credential, edit, nestedCredentials),
    finding([47, 13], credential, edit, [keyInputs, credentialsKey]),
    finding([50, 15], credential, detach, [keyInputs, credentialsKey]),
    finding([55, 11], "clean", edit, [outside]),
    finding([57, 15], "clean", detach, [outside]),
    finding([63, 11], "clean", edit, [unequal], checkoutAndGo)
  ];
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
const externalMetadataMissing =
  "No approved metadata for this external reference";
const workspaceCheckout = "Earlier checkout can change workspace contents";
const workspaceScript = "Earlier script can change workspace contents";
const unavailableRows = [
  [2, 29, "example/action@v1", externalMetadataMissing],
  [3, 31, "./unreadable", "Local input metadata is unavailable"]
] as const;
const localRows = [
  [2, 93, "./local", workspaceCheckout],
  [3, 73, "./local", workspaceCheckout],
  [4, 71, "./local", workspaceScript],
  [5, 51, "./local", workspaceScript],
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
  const expected = {
    code,
    file,
    line: 6,
    column: 11,
    input: "cache",
    reference,
    advice: "omit",
    actions: [reference],
    anchors: []
  };
  return { file, files, expected };
};

await suite("R35", { concurrency: 2 }, async () => {
  const reviewInputs = { ...unavailableFiles, ...reviewFiles };
  const literal = literalCases();
  const alias = aliasCases();
  const continuation = continuationCases();
  const files = {
    ".github/scripts/action-inputs.json": "{}",
    ...literal.files,
    [literal.file]: literal.findings,
    ...alias.files,
    ...continuation.files
  };
  await test("list output", async (t) => {
    const entries = await jsonOutput(reviewInputs, 0, "--list");
    await t.test("lists contextual defaults", () => {
      assert.ok(
        entries.some(
          (row) =>
            "kind" in row &&
            row.kind === "context-dependent" &&
            "reference" in row &&
            typeof row.reference === "string" &&
            "input" in row &&
            typeof row.input === "string" &&
            "condition" in row &&
            typeof row.condition === "string" &&
            row.condition.trim().length > 0
        )
      );
    });
    await t.test("lists calls left to review", () => {
      assert.deepEqual(
        entries.filter((row) => "kind" in row && row.kind === "left-to-review"),
        [
          ...reviewsFor(review, localRows),
          ...reviewsFor(unavailable, unavailableRows)
        ]
      );
    });
  });

  await test("ignores custom values and calls left to review", async () => {
    assert.deepEqual(
      await jsonOutput({ ...literal.files, ...reviewInputs }, 0),
      []
    );
  });

  await test("diagnostic output", async (t) => {
    const findings = Map.groupBy(await jsonOutput(files, 1), (entry) =>
      "file" in entry ? entry.file : undefined
    );
    await t.test("reports only literals equal to the declared default", () => {
      assert.deepEqual(
        new Set(findings.get(literal.file)?.map(project)),
        new Set(literal.expected.map((row) => [code, literal.file, ...row]))
      );
    });
    await t.test("traces YAML aliases and advises edits at the caller", () => {
      assert.deepEqual(
        new Set(findings.get(alias.file)),
        new Set(alias.expected)
      );
    });
    await t.test("uses bundled defaults after empty workflows", () => {
      assert.deepEqual(findings.get(continuation.file), [
        continuation.expected
      ]);
    });
    assert.deepEqual(
      new Set(findings.keys()),
      new Set([literal.file, alias.file, continuation.file])
    );
  });

  await test("reports plain diagnostics on stderr through the last workflow", async () => {
    const { stdout, stderr } = await cli(files, 1);
    assert.equal(stdout, "");
    const diagnostics = stderr.trimEnd().split("\n");
    assert.equal(
      diagnostics.length,
      literal.expected.length + alias.expected.length + 1
    );
    assert.partialDeepStrictEqual(diagnostics, [
      `${alias.file}:26:18: ${code}: "clean" for "actions/checkout@v7" equals the default. Hand edit "clean" and preserve its alias references. &value is defined at ${alias.file}:7:23 and used at ${alias.file}:23:13, ${alias.file}:26:18.`
    ]);
    assert.equal(
      diagnostics.at(-1),
      `${continuation.file}:6:11: ${code}: "cache" for "actions/setup-go@v7" equals the default. Omit "cache".`
    );
  });
});
