# Copy the Markdown rules

Use this directory as the source for a new checkout.
When updating from the [upstream profile](https://github.com/ririnto/sinon/pull/508), compare its `tooling/pnpm/rules/` with the local rules first.
Keep the license files with their implementations.
Use the Node.js version in [package.json](../package.json) and the Markdownlint dependencies in the [pnpm workspace](../pnpm-workspace.yaml).

## Copy the profile

1. Check that the destination's `.gitignore` excludes `node_modules/` at every level.
   The Markdownlint configuration follows Git ignores, so missing entries can include dependency documentation in the scan.
2. Copy the rule modules listed in [`customRules`](../.markdownlint-cli2.jsonc) into the destination's `rules/` directory.
3. Include [markdown-prose.ts](markdown-prose.ts) for the relative skill link check, [markdownlint-cli2.d.ts](markdownlint-cli2.d.ts) for type checking and the adjacent `.LICENSE` files.
4. Merge the corresponding `config` and `customRules` entries into the destination's `.markdownlint-cli2.jsonc`.
   Keep existing table separator checks and register each rule once.
   When migrating from a box character search-and-replace rule, remove the old entry.
   Remove its plugin and dependency only if no other rule uses them.
5. Copy [markdown-profile.test.ts](markdown-profile.test.ts) and the [prose fixtures](fixtures/prose-format/) with their relative paths intact.
6. Include [the script checker](../tests/checks/check-typescript-scripts.ts) and its [allowlist](../tests/checks/typescript-script-allowlist.json) under `tests/checks/` because the profile tests exercise both.
7. Add the `check:markdownlint-cli2` and `check:typescript-scripts` entries from [package.json](../package.json) to the destination's scripts.

## Coverage

- Write English prose with one sentence per source line and avoid semicolon joins.
  The prose check skips code, links, frontmatter and Korean prose.
- Use `+--` and `|` for ASCII trees because the box character check includes code blocks.
- The em dash check covers visible prose and link labels but skips code, link destinations and image alt text.
- Refer to a skill by name when a relative link to its entry file would depend on where the reader installed it.

## Check the copy

Run these commands from the destination Git checkout after installing dependencies.

```sh
pnpm check:markdownlint-cli2
node --test rules/markdown-profile.test.ts
pnpm check:typescript-scripts
```

If a rule fails to load, check its imports and paths relative to the configuration.
The script checker inspects tracked and unignored `.js`, `.jsx`, `.cjs` and `.mjs` files.
If a host requires one of those extensions, record the exact project-relative path and a nonempty reason in the allowlist.
