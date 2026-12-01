# Contributing

Read the affected target's README before changing the repository.
Document the problem, affected targets, and acceptance criteria in the task context or pull request.
Create an issue when it helps coordination or tracking, using the bug report template for failures or the change request template for improvements.
When related issues exist, link them instead of expanding a completed issue's scope.

## Documentation

Check Markdown rendering, relative links, and instruction loading paths after editing.
Use the repository's `.markdownlint-cli2.jsonc` when running Markdown lint.
Write one sentence per source line and at most one sentence per table cell.
Use a GitHub Alert for an essential condition or caution.

### Contributor validation

The [GitHub validation workflow](workflows/check.yml) runs Go-managed tooling checks on every pull request without building targets or publishing releases.
The separate [build validation workflow](workflows/validate-builds.yml) runs nonpublishing GoReleaser snapshots on build-relevant pull requests, using native amd64 for every metadata target and native arm64 for all except Vector's fixed x86_64 archive.
Each matrix job downloads sources, builds and packages them in an isolated checkout and distribution directory, then uploads an architecture-named package without sharing release caches or credentials.
GitLab starts branch child pipelines automatically and offers an optional manual build for each target.
GitLab tag releases run automatically.
GitLab Go jobs use `golang:alpine` with Go's default `GOTOOLCHAIN=auto` behavior honoring the `go.mod` directive.
The GitLab package component invokes GoReleaser, after the shared rootless Task driver completes without Docker-in-Docker.
GitLab reuses signed APK downloads in its declared `APK_CACHE_DIR`, isolated by runner, while refreshing repository indexes on every job.
Node, pnpm, and Java checks run through local contributor hooks.
The GitHub validation workflow also supports manual runs.
GitHub and GitLab run the following checks through `go tool task`.
GitLab completes these checks before generating its package pipeline.

- Go module checks
- Go tests
- golangci-lint
- NilAway
- Shell formatting
- Jsonnet formatting

The GitHub job also checks the GoReleaser configuration and runs `--version` on `buildctl` and `buildkitd`.

Install the Node.js version supported by `package.json` and the pnpm version declared there for Node-side tooling.
Install the Go version declared in `go.mod` for repository tasks and Go-managed contributor tools.
Install Java 25 or a compatible Java runtime for `pnpm check:formal-verification`, which also runs through `pnpm check` and Git hooks.
Use `go tool task test`, `go tool task fmt`, and `go tool task tidy`.
Invoke managed tools through tool-named Task tasks with arguments after `--`.
On macOS, Go-managed tools may compile dependencies that require system SDK headers through CGO.
Export `SDKROOT=$(xcrun --show-sdk-path)` when the compiler or linker cannot locate the system SDK.
The following tools are managed through the root `go.mod`:

- Task
- shfmt
- Jsonnet
- jsonnetfmt
- golangci-lint
- NilAway
- GoReleaser
- buildctl
- buildkitd

`go tool task tidy` updates the root `go.mod` and `go.sum`.
GoReleaser's test dependency Dockertest still imports `github.com/opencontainers/runc/libcontainer/user`, a package removed from runc.
The root module resolves the old import to an earlier release of `github.com/moby/sys/user`.
BuildKit uses the canonical import path, and Go rejects using the same module version under both paths.

Kong parses the download and metadata command arguments and provides their help output.
NilAway checks repository packages through `go tool task nilaway -- ./...`.

The Taskfile selects tracked shell scripts and contributor hooks with NUL-delimited Git output and invokes shfmt through typed-list Task iteration.
The shfmt task owns the shared two-space indentation and case indentation flags, while callers select check or write mode.
Tool tasks quote each CLI_ARGS_LIST element separately so argument boundaries remain explicit.
Use `go tool task jsonnetfmt -- -i` to format the package pipeline and `go tool task jsonnetfmt -- --test` to check it.
`go tool task buildctl -- --help` exposes the same Go-managed BuildKit client used by the build task.
Local container builds use compose.yaml with a golang-based non-root image and the upstream daemonless BuildKit script.
Run `mkdir -p .cache dist`, `docker compose build build`, and `docker compose run --rm build <target>` from the repository root.
The dedicated container relaxes seccomp and masked system paths as described in the [official rootless Docker guidance](https://github.com/moby/buildkit/blob/v0.34.2/docs/rootless.md#docker).
It keeps BuildKit's process sandbox, uses the native snapshotter without a FUSE device, and never mounts the Docker socket.
Run direct local builds as a non-root user on a Linux host with these prerequisites:

- BuildKit
- RootlessKit
- runc
- Subordinate UID/GID mappings
- Unprivileged user namespaces
Go manages the BuildKit client and daemon through `go.mod`.
GitHub installs distribution-packaged `rootlesskit`, `uidmap`, and `runc` without changing host security controls.
Use Compose on macOS and Windows.
GitLab builds use a non-root user with subordinate UID and GID ranges of `100000:65536`.
The runner must permit unprivileged user namespaces and rootless mounts.
The job uses `--oci-worker-no-process-sandbox` because the container masks `/proc`, so build processes share the daemon process namespace.
This runner-specific compromise differs from Compose, which keeps the process sandbox enabled.
Self-managed GitLab runners should follow [GitLab's tailored seccomp guidance](https://docs.gitlab.com/ci/docker/using_buildkit/#rootless-build-fails-with-permission-errors) rather than changing security settings from job scripts.
See the root README for [build configuration and invocation examples](../README.md#build-configuration).
Run the checks from the repository root:

```sh
pnpm install --frozen-lockfile
pnpm check
pnpm fix
```

The root package manifest references Node-side tooling through the pnpm workspace catalog.
The lockfile records the resolved dependency graph.
Run `pnpm run` from the repository root to list the current `check:*` scripts defined in [`package.json`](../package.json).
`pnpm check` runs the full set of root scripts that match `check:*`.

Markdown validation uses pnpm and markdownlint-cli2, including the `code-block-style` rule for fenced code blocks.
`fix` applies the following changes:

- Markdown lint fixes
- Shell formatting through the Go-managed Task entrypoint
- Jsonnet formatting through the Go-managed Task entrypoint
- Ultracite fixes

Markdownlint loads the shared profile's custom checks through `customRules`.
See the [Markdown rule copy guide](../rules/copy-markdown-rules.md) for the copied assets and local rule behavior.
The `docs/prose-format` rule reports sentence and semicolon joins in English prose and checks table cells individually.
The `docs/no-relative-skill-links` rule reports relative destinations that name a `SKILL.md` file.
`check:typescript-scripts` reports tracked or unignored `.cjs` and `.mjs` files without a documented exception.
`check:test-markdown-rules` runs the local rule behavior tests.
The `docs/no-box-drawing` rule reports the first Unicode box-drawing character per line, including fenced code, without automatic replacements.
The `docs/no-em-dash` rule rejects em dashes in text tokens while skipping code spans, code blocks, HTML tokens, and image alt text.
Static Builds retains the default `single-title` front matter check.
Static Builds allows `br` as inline HTML in tables and rejects `code`.
The local `docs/table-separators` rule requires exactly three hyphens in each table delimiter cell.
It preserves alignment colons and fixes only the delimiter hyphens.
`check:test` runs the Go tests.
The CLI configuration respects Git ignore files.
Only the supported `customRules` spelling loads packages through the installed CLI2 loader.
The lowercase `customrules` spelling does not register rules through this entrypoint.
All checks exclude ignored build outputs and source caches.
These checks run without building targets or invoking release jobs.
Check target mapping with `go tool task manifest -- get-target-from-tag <tag>` without creating a tag.
Render a tag child pipeline with the Jsonnet `--tla-str release_tag=<tag>` argument and one explicit target.
Use `TAG=<target>-local pnpm build <target>` for nonpublishing build, archive, and checksum checks.
Run packaging for one target at a time because `--clean` removes only the GoReleaser `dist/packages` directory.
The Compose service and `TAG=<target>-local pnpm build <target>` use this same snapshot flow.
Compose defaults `TAG` to `local`, but never supplies a default target.
Live release publication is separate from configuration validation.
Node dependencies are development-only and are excluded from the Docker build context.
Dockerfiles copy explicit target inputs and release packaging selects only metadata-listed target outputs.

### Contributor toolchain standards

The JavaScript and TypeScript lint, formatter, and compiler configurations form one contributor-tooling group.
`oxlint.config.ts` extends `ultracite/oxlint/core` and preserves its environment, ignore patterns, rules, and test overrides.
The preset supplies these native plugins:

- ESLint
- TypeScript
- Unicorn
- Oxc
- import
- JSDoc
- Node
- Promise
The same configuration loads repository-owned plugins from `plugins/` to check function-body spacing and adjacent test registrations without replacing the base rules.
The test spacing rule recognizes registrations imported from Vitest, Jest globals, and Bun, but does not recognize `node:test` registrations.
`oxlint.config.ts` enables type-aware lint for both `check:ultracite` and `fix:ultracite`.
`check:typescript` checks those TypeScript files through `tsconfig.json` and the Node LTS compiler preset.

| Pillar | Effective enforcement | Applicable scope and rationale |
| --- | --- | --- |
| Performance | Ultracite core `no-await-in-loop`, `unicorn/prefer-set-has`, and `unicorn/prefer-array-some`, plus `oxc/no-accumulating-spread`. | The linted tooling checks sequential work, collection operations, and repeated accumulator copies. |
| Stability | Ultracite core `no-unsafe-finally`, `no-unsafe-optional-chaining`, `no-constant-condition`, and `import/no-cycle`, plus type-aware lint, TypeScript checking. | Tooling receives static checks for unsafe control flow, invalid accesses, and types. |
| Maintainability | Core `no-unused-vars` and `import/no-duplicates`, spacing rules, and Markdownlint MD046. | Tooling avoids unused bindings and duplicate imports while documentation uses consistent code blocks. |
| Consistency | Core `prefer-named-capture-group` and `require-unicode-regexp`, Markdownlint `table-column-style`, and the local `docs/no-box-drawing` rule. | Linted tooling and maintained Markdown retain readable regex captures, compact tables, and portable tree markers. |

These static checks do not establish measured performance improvements or target runtime acceptance.

### Formatter safety

`oxfmt.config.ts` spreads `ultracite/oxfmt`, preserves its required ignores, excludes Markdown, and sets `trailingComma` to `none`.
The inherited formatter can sort bound imports, rewrite recognized embedded or Tailwind literals, and normalize comments or raw literal spellings.
`fix:ultracite` runs Ultracite's automatic fixes.
Automatic JavaScript and TypeScript fixes can remove module side effects and require individual review.

Formatter acceptance requires unchanged parsed values, meaningful member order, literal contents, and comments, followed by an idempotent second pass.
Conditional package exports and YAML command scalars require fresh safety verification when their contents change.
Ultracite remains the only CLI caller of Oxlint and Oxfmt.

Run `pnpm audit --prod --audit-level low` for production dependency scope.
Report `pnpm audit --audit-level low` findings separately, including upstream findings without available patches.
Do not add audit exclusions or change lint rules to hide findings.

### Git hooks

Dependency installation runs Husky's `prepare` script in this checkout.
Husky installs the tracked `.husky/pre-commit` and `.husky/pre-push` hooks through `.husky/_`.
The hooks invoke `pnpm pre-commit` and `pnpm pre-push` respectively.
Both scripts run the complete contributor checks and block Git operations when a check fails.
Install the documented native tools before committing or pushing.
Preserve existing hook owners through reviewed composition when adopting these hooks in an existing checkout.

## Commits and pull requests

Create a feature branch from the current `main` branch.
Keep each change focused and reviewable.
Use a commit title followed by a blank line and a body.
Explain the reason, main changes, verification results, and material limitations in the body.
Use one sentence per source line in commit bodies, issues, and pull requests.

Open an ordinary pull request against `main` using the repository's pull request template.
Link a related issue when one exists and report the commands and results that cover the change.
Mark failed and unrun checks as such.
Review the complete posted change and confirm its current head before normal server-side integration.
Publish through the feature branch and pull request rather than pushing changes directly to `main`.

## Verification

Explain in the task context, pull request, or related issue when existing guards remain because inversion requires artificial flags or deeper nesting.

Run `pnpm check:workflow-input-defaults` to check for action inputs that repeat their declared defaults.
Run `pnpm check:test-workflow-input-defaults` to run the checker's tests.

Run `go tool task test` for the retained command tests.
The contributor check entrypoint includes these tests, `go tool task golangci-lint -- run ./...` checks, and `go tool task shfmt -- -d` formatting through Task.
Target builds run their Dockerfile verify stages without per-target verify scripts or external runtime harnesses.
The custom healthcheck module remains maintained production source.

For build changes, run the nonpublishing GoReleaser snapshot command for each affected target and inspect its exported binaries, archive members, and checksum before creating release tags.
The release workflows run on release tags or reusable workflow calls.
The contributor check workflow runs on pull requests or manual requests with read-only repository access.
Do not create release tags to validate documentation changes.
