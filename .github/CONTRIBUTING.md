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

The [GitHub validation workflow](workflows/check.yml) runs `pnpm check` without building targets or publishing releases.
The separate [build validation workflow](workflows/validate-builds.yml) runs nonpublishing GoReleaser snapshots on build-relevant pull requests, using native amd64 for every metadata target and native arm64 for all except Vector's fixed x86_64 archive.
Each matrix job downloads sources, builds and packages them in an isolated checkout and distribution directory, then uploads an architecture-named package without sharing release caches or credentials.
GitLab starts branch child pipelines automatically and offers an optional manual build for each target.
GitLab tag releases run automatically.
GitLab Go jobs use `golang:alpine` with Go's default `GOTOOLCHAIN=auto` behavior honoring the `go.mod` directive.
The GitLab package component invokes GoReleaser, after the shared rootless Task driver completes without Docker-in-Docker.
GitLab reuses signed APK downloads in its declared `APK_CACHE_DIR`, isolated by runner, while refreshing repository indexes on every job.
The GitHub validation workflow runs on pull requests and manual requests.
GitHub runs each of the following Task checks through `pnpm check`.
GitLab runs the same checks through `go tool task check:go` before generating its package pipeline.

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
Install dependencies from the repository root with `pnpm install --frozen-lockfile` (see [Git hooks](#git-hooks)).

For contributor validation, run `pnpm check` from the repository root.
The checks exclude ignored build outputs and source caches and do not build targets or invoke release jobs.

`pnpm fix` is optional and can rewrite files, including the generated statechart.
If you apply fixes, review the diff and rerun `pnpm check`.
Use the [package scripts](../package.json) for the individual checks and fixes.
See the [Markdown rule copy guide](../rules/copy-markdown-rules.md) when maintaining the shared lint profile.

Run `pnpm check:workflow-input-defaults` to find redundant GitHub Actions inputs.
Use `--repository <path>` to check another checkout against the [action defaults](scripts/action-inputs.json) bundled with the [checker](scripts/workflow-input-defaults.ts).

### Go-managed tools

Run `pnpm check:test` for both test suites, `pnpm check:test:go` for Go, or `pnpm check:test:node` for Node.
To select Go tests, pass flags after `--`, as in `go tool task check:test:go -- -run TestManifestQueries`.
With `go tool task check:go`, only the Go tests receive those flags.
Run `go tool task check:golangci-lint` or `go tool task check:nilaway` to analyze all Go packages.
Arguments after `--` replace each analyzer's defaults, as in `go tool task check:golangci-lint -- run ./cmd/...`.
Use `go tool task fmt` to format Go code.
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

`go tool task check:go-mod` reports changes to `go.mod` and `go.sum` without writing them.
`go tool task tidy` applies those changes.
GoReleaser's test dependency Dockertest still imports `github.com/opencontainers/runc/libcontainer/user`, a package removed from runc.
The root module resolves the old import to an earlier release of `github.com/moby/sys/user`.
BuildKit uses the canonical import path, and Go rejects using the same module version under both paths.

Kong parses the download and metadata command arguments and provides their help output.

The Taskfile selects tracked shell scripts and contributor hooks with NUL-delimited Git output and invokes shfmt through typed-list Task iteration.
Use `go tool task check:shfmt` to check formatting and shell policy, and `go tool task fix:shfmt` to apply formatting.
Both tasks use two-space indentation and indent case labels.
Tool tasks quote each CLI_ARGS_LIST element separately so argument boundaries remain explicit.

Run `go tool task check:jsonnetfmt` to check the [shell policy](../rules/prefer-echo.jsonnet) and the GitLab package pipeline.
Use `go tool task fix:jsonnetfmt` to format both files or `go tool task jsonnetfmt -- -i` to format only the pipeline.

### Target builds and packaging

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

Write contributor tools, configuration modules, and tests in TypeScript.
`pnpm check:typescript-scripts` checks tracked and unignored JavaScript files for [documented host requirements](../rules/copy-markdown-rules.md).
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
Separate adjacent tests, suites, and lifecycle hooks with one blank line at module scope or directly inside a suite callback.
The spacing rules follow imports from `node:test`, `vitest`, `@jest/globals`, and `bun:test`, including aliases, namespace members, and the Node default export.
They leave gaps containing comments alone and ignore shadowed names, dynamic properties, and unrelated calls such as `t.test()`.
Inside functions, keep blank lines out of executable code except after a directive prologue and between sibling registrations in a suite.
Blank lines inside comments and template text are preserved.
`oxlint.config.ts` enables type-aware lint for both `check:ultracite` and `fix:ultracite`.

Run `pnpm check:typecheck` to check the root project's `.ts`, `.tsx`, `.mts`, and `.cts` files.
Run `pnpm --filter @static-builds/formal-verification check:typecheck` to check the formal verification package's `.ts` files.
Each package's `tsconfig.json` uses the Node LTS preset, enables `noEmit`, and includes dotfiles and files in hidden directories.
The root project excludes the formal verification package and the `.agents/skills` symlink so `pnpm check` type-checks each project once.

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
Both hooks run `pnpm check` and block Git operations when a check fails.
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

Target builds run their Dockerfile verify stages without per-target verify scripts or external runtime harnesses.
The custom healthcheck module remains maintained production source.

For build changes, run the nonpublishing GoReleaser snapshot command for each affected target and inspect its exported binaries, archive members, and checksum before creating release tags.
The release workflows run on release tags or reusable workflow calls.
The contributor check workflow uses read-only repository access.
Do not create release tags to validate documentation changes.
