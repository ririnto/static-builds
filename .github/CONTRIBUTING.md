# Contributing

Read the affected target's README before editing.
Link related issues and keep the change within its acceptance criteria.

## Documentation

Use one sentence per source line and at most one per list item or table cell.
Use a GitHub Alert for an essential condition or caution.
Check examples against their actual entry points and keep historical evidence in the associated issue or pull request rather than copying output into the guide.
Run `pnpm check:markdownlint-cli2` and check relative links.

## Contributor checks

Install the Go version in [go.mod](../go.mod) and Node.js and pnpm versions in [package.json](../package.json).

```sh
pnpm install --frozen-lockfile
pnpm check
```

Contributor checks do not build targets or publish releases.
The formal verification check uses the TLC runtime installed by pnpm.
The GitHub [tooling workflow](workflows/check.yml) runs Markdown lint alone for pull requests that modify only the contents of the root README, target READMEs or this guide.
Build-relevant changes run separate [musl](workflows/check-builds.yml) and [glibc](workflows/check-glibc.yml) snapshots.
See [CI behavior](../README.md#ci-behavior).
GitLab runs `go tool task check:go` before generating the package pipeline.

### Go-managed tools

Run `go tool task` to list tasks and use the [package scripts](../package.json) for focused checks.
Pass Go test flags with `go tool task check:test:go -- -run TestManifestQueries`.
`go tool task check:golangci-lint` builds the custom linter using the root module and [NilAway configuration](../.custom-gcl.yaml).

On macOS, use `export SDKROOT=$(xcrun --show-sdk-path)` if CGO cannot find system SDK headers.

Keep the module replacement in [go.mod](../go.mod) while GoReleaser's test dependency Dockertest imports `github.com/opencontainers/runc/libcontainer/user`.
BuildKit uses the canonical `github.com/moby/sys/user` path and Go rejects the same module version under both paths.

### Target builds and packaging

Use the [nonpublishing snapshot](../README.md#build-and-package-without-publishing) for changes to target builds.
Keep target verification in Dockerfiles and inspect the exported binaries and archive members before release.
The custom healthcheck module requires separate runtime evidence for behavior changes.

The [GitLab component](../templates/static-release.yml) requires a Docker executor with GitLab Runner 17.5 or later, `FF_GIT_URLS_WITHOUT_TOKENS`, unprivileged user namespaces, subordinate UID and GID ranges and rootless mounts.
The GitLab container masks `/proc`, so the BuildKit daemon uses `--oci-worker-no-process-sandbox` while Compose retains the process sandbox.
Follow [GitLab's seccomp guidance](https://docs.gitlab.com/ci/docker/using_buildkit/#rootless-build-fails-with-permission-errors) rather than changing security controls in job scripts.

### GitLab package recovery

Default branch pushes compare each official upstream version with the [four required files](../README.md#gitlab-package-files) under `packages/generic/<target>/<version>/`.
To test a package without publishing, start a branch pipeline in GitLab and run the manual build for that target.
For local checks, install `curl` and `jq` and run `go tool task check:test:go -- -run TestGitLab` against the isolated HTTP registry.

The generator needs `CI_JOB_TOKEN` access to list packages and their files.
The publisher also needs permission to upload generic packages.
If the API rejects a request, check the job log and the triggering user's package permissions before retrying.

1. Retry the failed publication job while its original build artifacts are available.
2. Check the registry for both archives and their matching checksum files.
3. If a digest conflicts or cannot be verified, preserve the existing files and compare them with the original artifacts before attempting recovery.

Publication jobs for the same target and version run one at a time.
Each job verifies both archives and their checksums, skips a complete version and fills gaps only when existing files match.
A rebuild can produce different bytes for the same upstream version.

### Contributor toolchain standards

Write Node-side tools, configuration modules and tests in TypeScript.
Run type checks in their own projects, keeping hidden directories in both projects' discovery paths.
The root `pnpm check:typecheck` excludes the separate formal package.
Run `pnpm --filter @static-builds/formal-verification check:typecheck` for that package.

Use Ultracite for JavaScript and TypeScript formatting and type-aware lint.
Review automatic fixes for changed behavior, side effects, literals and ordering as required by [AGENTS.md](../AGENTS.md).
Run `pnpm audit --prod --audit-level low` for production dependencies and report `pnpm audit --audit-level low` findings separately.
See the [Markdown rule copy guide](../rules/copy-markdown-rules.md) for profile updates.

### Git hooks

Husky installs [pre-commit](../.husky/pre-commit) and [pre-push](../.husky/pre-push).
Keep both enabled, fix their failures and run the complete contributor checks when required.
Preserve existing hook owners when adopting them in another checkout.

## Capturing runtime output

Run the target's capture commands on a Linux host that supports the selected architecture.
Record the repository revision, target versions, platform, environment, commands and exit results in the associated issue or pull request.
A new capture verifies the current build, not an unknown historical environment.

## Commits and pull requests

Use an isolated branch from current `main` and the [pull request template](pull_request_template.md).
Describe the reason, changes, verification results and material limitations, with one sentence per source line.
Link related issues, distinguish failed and unrun checks, and confirm the posted diff and current head before merging.
Keep direct pushes off GitHub `main` and mirror GitLab `main` only as described in [AGENTS.md](../AGENTS.md).
Use the read-only contributor workflow for documentation changes and leave release tags untouched.
