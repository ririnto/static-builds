# Coupled source updates

Run `pnpm --filter @static-builds/formal-verification check:metadata-update` from the repository root.
The [driver](../../scripts/metadata-update/check.ts) uses the updater's [test fixture](../../../update-metadata-dependencies/scripts/fixture.ts) to run the [CLI](../../../update-metadata-dependencies/scripts/update.ts) against temporary manifests.
The [model](../../assets/metadata-update/MetadataUpdate.tla) reads the resulting observations through TLC's JSON module.

## Inputs and observations

Two targets share a source template and a third uses the same version key with a different template.
The plan requests a single upgrade from 3.4.8 to 3.4.9.
The model requires exactly one observation for each of 96 combinations.

| Input | Values |
| --- | --- |
| Starting pins | Each coupled target independently starts at the old or new version. |
| Selected targets | Neither, first, second, or both in manifest order. |
| Evidence | Matching links, the old archive, or a malformed HTTPS support link. |
| Mode | Preview or `--write`. |

The driver records the process exit status and matches the entire resulting file against the four possible manifests.
Any other content maps to an empty pin tuple, which fails the file invariant even if only whitespace or the independent target changed.

## Transition contract

TLC starts with two old pins or one drifted pin.
It can reach two new pins only through an observed write and can then try the same plan again.
It composes separate CLI observations whenever the resulting manifest matches the next starting manifest.

- `Decision` requires exit zero exactly when both pins are old, both targets are selected and the evidence matches.
- `AllOrNothing` requires a valid write to advance both pins and every preview or rejection to preserve all bytes.

A counterexample shows the input, exit status and resulting pins in `last`.
Use those values to replay the case with the fixture.
The check assumes deterministic sequential calls and observes the file only after each process exits.
It does not establish crash safety, concurrent writer behavior, upstream availability or correctness for other plans.
