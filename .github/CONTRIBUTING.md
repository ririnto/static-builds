# Contributing

Read the affected target's README before editing.
Record the problem, affected targets and acceptance criteria in the task or pull request.
Link related issues and keep completed issues within their original scope.
For work that needs coordination, open a [bug report](ISSUE_TEMPLATE/bug_report.yml) or [change request](ISSUE_TEMPLATE/change_request.yml).

## Documentation

Use one sentence per source line and at most one per list item or table cell.
Use a GitHub Alert for an essential condition or caution.
Run `pnpm check:markdownlint-cli2` with the [repository configuration](../.markdownlint-cli2.jsonc).
Check rendered Markdown, relative links and instruction loading paths.
Preserve recorded output and verify example commands against their actual entry points.

## Contributor checks

Install the Go version in [go.mod](../go.mod) and the Node.js and pnpm versions in [package.json](../package.json).
The formal verification check uses the TLC native runtime installed by pnpm.
Run these commands from the repository root.

```sh
pnpm install --frozen-lockfile
pnpm check
```

Installation sets up the [Git hooks](#git-hooks).
The checks exclude ignored build output and source caches.
They run without building targets or publishing releases.

Use the [package scripts](../package.json) to isolate a failure.
`pnpm fix` can rewrite files, including the generated statechart.
Review the diff and rerun `pnpm check` after any automatic fixes.

- The GitHub [tooling checks workflow](workflows/check.yml) runs Markdown lint for pull requests that only edit the contents of the root README, target READMEs, or this guide and runs the full contributor checks with GoReleaser and BuildKit probes for other pull requests and manual requests.
- [GitLab](../.gitlab-ci.yaml) runs the [Go-managed checks](../Taskfile.yaml) through `go tool task check:go` before generating the package pipeline.
- The separate [musl build checks](workflows/check-builds.yml) and [glibc build checks](workflows/check-glibc.yml) build snapshots on build-relevant pull requests.
  See [CI behavior](../README.md#ci-behavior) for artifacts and platform coverage.

Run `pnpm check:workflow-input-defaults` to find redundant GitHub Actions inputs.
Use `--repository <path>` to check another checkout against the [action defaults](scripts/action-inputs.json) bundled with the [checker](scripts/workflow-input-defaults.ts).

### Go-managed tools

Run `go tool task` to list tasks and use `go tool task manifest -- --help` for metadata queries.
Use `pnpm check:test` for both test suites, `pnpm check:test:go` for Go or `pnpm check:test:node` for Node.

- To select Go tests, pass flags after `--`, as in `go tool task check:test:go -- -run TestManifestQueries`.
  Only the Go tests receive those flags with `go tool task check:go`.
- Run `go tool task check:golangci-lint` for GolangCI-Lint, NilAway, and Ruleguard checks across all Go packages.
  Arguments after `--` replace the analyzer defaults, as in `go tool task check:golangci-lint -- run ./cmd/...`.
  The task builds a temporary custom linter using the GolangCI-Lint version from `go.mod` and the NilAway pin from [the plugin configuration](../.custom-gcl.yaml).
- Run `go tool task fmt` to format Go code.
- Run `go tool task check:go-mod` to preview changes to `go.mod` and `go.sum` before applying them with `go tool task tidy`.
- Use `go tool task check:shfmt` for tracked shell scripts and hooks.
  Run `go tool task fix:shfmt` to apply formatting.
- Use `go tool task check:jsonnetfmt` to check the [shell policy](../rules/prefer-echo.jsonnet) and [package generator](../.gitlab/ci/package-pipeline.gitlab-ci.jsonnet).
  Run `go tool task fix:jsonnetfmt` to format both or `go tool task jsonnetfmt -- -i` for the generator alone.

On macOS, CGO dependencies may require system SDK headers.
If the compiler or linker cannot find them, run `export SDKROOT=$(xcrun --show-sdk-path)`.

Keep the module replacement in [go.mod](../go.mod) while GoReleaser's test dependency Dockertest imports `github.com/opencontainers/runc/libcontainer/user`.
The package was removed from runc.
BuildKit uses the canonical `github.com/moby/sys/user` path and Go rejects the same module version under two paths.
The replacement resolves the old import to an earlier version.

### Target builds and packaging

Choose a [Compose build](../README.md#local-container-builds) on macOS or Windows or configure [rootless BuildKit](../README.md#build-configuration) on Linux.
Use `go tool task buildctl -- --help` to inspect client options.
For a [nonpublishing snapshot](../README.md#build-and-package-without-publishing), run `TAG=<target>-local pnpm build <target>`.
Preserve earlier packages before the next snapshot clears `dist/packages/`.

The [GitHub setup action](actions/setup-buildkit/action.yml) installs missing native tools without changing runner security controls.
The build job in the [GitLab component](../templates/static-release.yml) needs unprivileged user namespaces, subordinate UID and GID ranges and rootless mounts.
Use a Docker executor with GitLab Runner 17.5 or later and support for `FF_GIT_URLS_WITHOUT_TOKENS`.
If the runner denies a mapping, check that the configured range is available for the non-root build user.
The container masks `/proc`, so the GitLab job uses `--oci-worker-no-process-sandbox` and build processes share the daemon's process namespace.
Compose retains the process sandbox.
On a self-managed GitLab runner, follow [GitLab's seccomp guidance](https://docs.gitlab.com/ci/docker/using_buildkit/#rootless-build-fails-with-permission-errors) and keep security changes out of job scripts.

Check tag resolution without creating a tag using `go tool task manifest -- get-target-from-tag <tag>`.
To inspect the child pipeline locally, pass the resolved target and `--tla-str release_tag=<tag>` to the [generator command](../.gitlab-ci.yaml).
See [GitLab CI](../README.md#gitlab-ci) for branch builds and publication permissions.

### Contributor toolchain standards

Write Node-side tools, configuration modules and tests in TypeScript.
Run `pnpm check:typescript-scripts` to check tracked and unignored JavaScript files.
See the [Markdown rule copy guide](../rules/copy-markdown-rules.md) for host exceptions and profile updates.

Run each type check in its own project.

- `pnpm check:typecheck` covers the [root project](../tsconfig.json).
- `pnpm --filter @static-builds/formal-verification check:typecheck` covers the [formal verification package](../.claude/skills/formal-verification/tsconfig.json).

Keep hidden directories in both projects' discovery paths.
The root includes both skill paths and TypeScript deduplicates the symlinked files.
The root excludes only the formal verification package from both paths because it has its own project.

Use `pnpm check:ultracite` for type-aware lint and formatting.
See the [lint configuration](../oxlint.config.ts) for the preset and [local plugins](../plugins).
Separate adjacent tests, suites and lifecycle hooks with a blank line at module scope or inside a suite callback.
Inside functions, reserve blank lines for a directive prologue or adjacent suite registrations.
Check the [spacing cases](../tests/spacing.test.ts) before changing import recognition or comment handling.
Static checks alone cannot establish performance or target runtime behavior.

### Formatter safety

Run JavaScript and TypeScript lint and formatting through Ultracite only.
Before applying `pnpm fix:ultracite`, review the [formatter settings](../oxfmt.config.ts).
Automatic fixes can reorder imports, remove module side effects, change embedded or Tailwind literals and normalize comments.
Check parsed values, meaningful member order, literal contents and comments, then confirm a second pass makes no changes.
Recheck conditional exports and YAML command strings whenever their contents change.

Run `pnpm audit --prod --audit-level low` for production dependencies.
Report `pnpm audit --audit-level low` findings separately, including upstream issues without patches.
Keep audit and lint coverage intact.

### Git hooks

Husky installs [pre-commit](../.husky/pre-commit) and [pre-push](../.husky/pre-push) through `.husky/_`.
Pre-commit checks staged changes for whitespace errors and conflict markers.
Pre-push runs Markdown lint, root type checking, and Ultracite.
Both block the Git operation on failure.
Run `pnpm check` for the full suite, which also runs in CI.
Check local tool versions and rerun the failed command before retrying.
When adopting the hooks in an existing checkout, review how to compose them with existing hooks and preserve their owners.

## Capturing runtime output

Run the target's capture commands from the repository root on a Linux host that can execute the selected architecture.
A [snapshot](../README.md#build-and-package-without-publishing) downloads and verifies the current build before packaging it.
Run the exported binaries from `dist/<target>/` and adjust paths if you supplied another `--output` destination.

Record the capture date, repository revision, selected metadata versions, platform, environment and exact commands.
Keep errors and exit results for the build separate from the output of the host commands.
A new capture describes the current build and cannot reconstruct an unknown historical environment.

## Commits and pull requests

Create a branch from the latest `main` and keep the change focused.
Use a commit title, a blank line and a body that explains the reason, changes, verification results and material limitations.
Put each sentence on its own source line in commit bodies, issues and pull requests.

Open a pull request against `main` using the [template](pull_request_template.md).
Link related issues and report the commands and results, including failed and unrun checks.
Review the complete posted change and confirm its current head before merging through the pull request.
Keep direct pushes off `main`.

## Verification

Explain in the task, pull request or issue when inverting an existing guard would require extra flags or deeper nesting.

For each affected build target, inspect the exported binaries, archive members and checksum before creating release tags.
Keep verification in the target Dockerfile.
The custom healthcheck module is maintained production source and requires separate runtime evidence for behavior changes.
Use the read-only contributor workflow for documentation changes and leave release tags untouched.
