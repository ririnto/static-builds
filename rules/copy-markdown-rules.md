# Copy the Markdown rules

Copy these files from `tooling/pnpm/rules/` to your repository's `rules/` directory.
Use the Node.js runtime and dependencies selected by the pnpm profile.

Static Builds uses the [Harness pnpm profile](https://github.com/ririnto/sinon/pull/508) with its existing em-dash and table separator checks.
Copy `no-relative-skill-links.ts`, its dependency `markdown-prose.ts`, and `harness-profile.LICENSE` to enable the shared relative skill link check.
Keep the existing `docs/table-separators` registration when the consumer already checks table delimiters.

| Rule | Files |
| --- | --- |
| `docs/prose-format` | `prose-format.ts` and `prose-format.LICENSE` |
| `docs/no-box-drawing` | `no-box-drawing.ts` and `no-box-drawing.LICENSE` |
| `docs/no-em-dash` | `no-em-dash.ts` and `no-em-dash.LICENSE` |

Merge these entries into your `.markdownlint-cli2.jsonc`.
When migrating the former box search-replace setup, remove its box entry and remove the plugin registration and dependency if no other search-replace rules use them.

```json
{
  "config": {
    "docs/no-box-drawing": true,
    "docs/no-em-dash": true,
    "docs/no-relative-skill-links": true,
    "docs/prose-format": true
  },
  "customRules": [
    "rules/no-box-drawing.ts",
    "rules/no-em-dash.ts",
    "rules/no-relative-skill-links.ts",
    "rules/prose-format.ts"
  ]
}
```

## Coverage

- `docs/prose-format` checks English sentence and semicolon joins in headings, paragraphs, and individual table cells.
- The prose check skips Markdown code, links, and frontmatter, and leaves Korean prose alone.
- `docs/no-box-drawing` checks U+2500 through U+257F in Markdown source, including code.
- Use `+--` and `|` for ASCII trees.
- `docs/no-em-dash` checks text in paragraphs, headings, lists, quotes, alerts, tables, and link labels.
- The em-dash rule skips code spans, fenced code, inline HTML `<code>` contents, link destinations, and image alt text.

## Verify the copy

Copy `markdown-profile.test.ts` and `fixtures/prose-format/` with the three rule files.
Run Markdownlint and the copied rule tests.

```sh
pnpm check:markdownlint-cli2
node --test rules/markdown-profile.test.ts
```

Copy `scripts/check-typescript-scripts.ts` and `scripts/typescript-script-allowlist.json` with the profile's `check:typescript-scripts` package script.
Run `pnpm check:typescript-scripts` from the target project root in a Git checkout.
The check reports `.js`, `.jsx`, `.cjs`, and `.mjs` paths in the Git index or unignored working tree.
For a host that requires one of those extensions, record the exact project-relative path and a nonempty reason in the allowlist.
