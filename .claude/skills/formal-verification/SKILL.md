---
name: formal-verification
description: Run and maintain the repository's formal checks when changing modeled behavior, including download lock ownership and cleanup.
---

# Formal verification

Use the [branch download model](references/branch-download/README.md) for archive lock ownership and descriptor cleanup.

Compare the implementation with the model's assumptions and [source mapping](references/branch-download/source-map.md).
Update the mapping when production boundaries change.

Run commands from the repository root.
After changing the model or its projection, run `pnpm generate:formal-verification`.
If the Mermaid source changes or the SVG is stale, run `pnpm render:statecharts` and review the updated diagram.

Run `pnpm check:formal-verification` to verify the model and both generated files.
If TLC reports an invariant violation, read the counterexample in the check output.
Use the source mapping to replay its actions through the affected production command.
