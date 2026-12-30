---
name: formal-verification
description: Run and maintain the repository's formal checks when changing modeled behavior, including download lock ownership, coupled source updates, and release tag selection.
---

# Formal verification

- Use the [branch download model](references/branch-download/README.md) for archive lock ownership and descriptor cleanup.
- Use the [metadata update model](references/metadata-update/README.md) for coupled source pins, plan rejection and preview behavior.
- Use the [tag selection proof](references/tag-selection/README.md) for longest-prefix selection and ambiguity rejection.

Compare the implementation with the assumptions and production boundaries documented beside each model.
Update the [download source mapping](references/branch-download/source-map.md) when ownership changes.

Run commands from the repository root.
After changing the download model or its projection, run `pnpm generate:formal-verification`.
If the Mermaid source changes or the SVG is stale, run `pnpm render:statecharts` and review the updated diagram.

Run `pnpm check:formal-verification` to verify both models, the Lean proof, actual tag selection replay and generated download diagrams.
If TLC reports an invariant violation, read the counterexample in the check output.
Use the corresponding model guide to replay the failing case through the production command.
