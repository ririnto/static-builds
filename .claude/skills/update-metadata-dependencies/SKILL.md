---
name: update-metadata-dependencies
description: Update Static Builds source versions and image tags in metadata.json to the newest checked releases within their existing supported upstream lanes.
---

# Update metadata dependencies

Read `AGENTS.md`, `.github/CONTRIBUTING.md`, the dependency update section in `README.md`, and the affected targets' READMEs.
Use GitHub `main` as the baseline.
Keep Go modules, pnpm dependencies, runner tools, and release policy out of this metadata update.

## Identify the lane

- Inspect each relevant `env` entry, `version_env_var`, and `downloads` template in `metadata.json` before looking for candidates.
- Trace each version and image through its Dockerfiles and search for other targets that intentionally share the same source pin.
- Use upstream support policy and the current pin to identify the existing lane, including channel, version series, distribution, variant, and architecture as applicable.
- Prefer an established LTS lane when upstream offers one, or the established stable lane otherwise.
- Compare versions using upstream ordering rather than lexical ordering or a generic latest-release endpoint.
- Keep the current pin and report the blocker if the lane is unsupported, the evidence is ambiguous, or no newer in-lane release can be confirmed.

## Check and edit

- Use the upstream support page or release notes to check the lane and the selected version.
- Check that the exact resolved source URL exists in the upstream archive, official release assets, or canonical repository tags.
- For images, use the official registry and confirm the exact tag and variants for the platforms the affected target builds.
- Preserve the existing image distribution, suite, and variant, including version-selection policies such as `golang:1-alpine` and `golang:1-trixie`.
- Update shared pins wherever the targets intentionally track the same version, such as nginx and nginx-upstream-healthcheck.
- Keep target names, archive names, release files, ABI settings, and tag prefixes unchanged unless an approved update actually requires a change.
- Prefer upstream release tags and retain maintained upstream branches where there is no suitable release tag.
- Do not substitute a commit hash, an image digest, a mirror guess, or a prerelease for a release without supporting evidence.

| Situation | Decision |
| --- | --- |
| HAProxy has a newer supported `3.4.x` patch and a newer `3.5.x` release. | Use the checked `3.4.x` patch and leave `HAPROXY_VERSION_SERIES` unchanged. |
| The [nginx download index](https://nginx.org/en/download.html) lists a newer mainline release than the pinned Stable series. | Check both nginx targets against the existing Stable series rather than adopting mainline. |
| The [Alpine support table](https://alpinelinux.org/releases/) lists a newer minor series. | Check the newest patch in the pinned supported minor series without substituting the newer minor. |
| Upstream release notes list a candidate but the exact rendered source archive is unavailable. | Keep the pin and report the missing asset instead of guessing a URL or changing lanes. |

Use [HAProxy's branch table](https://www.haproxy.org/), [Abseil's release policy](https://abseil.io/about/releases), and the [Go support policy](https://go.dev/doc/devel/release#policy) when applicable.
For other projects, follow the upstream owner from the existing source URL and check the matching release notes or versioned source index.

## Run a reviewed plan

The TypeScript CLI previews one dependency at a time.
Install the repository's pinned dependencies at its root before using either agent path.

```sh
pnpm --dir .claude/skills/update-metadata-dependencies run update --plan /tmp/reviewed-update.json
pnpm --dir .agents/skills/update-metadata-dependencies run update --plan /tmp/reviewed-update.json
pnpm --dir .claude/skills/update-metadata-dependencies run update --plan /tmp/reviewed-update.json --write
```

By default the CLI reads the repository's `metadata.json` through its own skill location.
Use `--metadata` with an explicit fixture path for a dry exercise.
Use an absolute path for the plan when launching with `pnpm --dir`.

Write the plan after checking upstream facts.
This example uses hypothetical version and evidence URLs and is not a proposed update.

```json
{
  "kind": "source",
  "key": "HAPROXY_VERSION",
  "old": "3.4.8",
  "next": "3.4.9",
  "lane": "3.4",
  "channel": "lts",
  "targets": ["haproxy"],
  "evidence": {
    "support": "https://project.example/support",
    "release": "https://project.example/releases/3.4.9",
    "artifacts": ["https://www.haproxy.org/download/3.4/src/haproxy-3.4.9.tar.gz"]
  }
}
```

- For a source plan, use the exact rendered URLs for every affected download in `artifacts`.
- For an image plan, use the official registry links for the reviewed fixed tag and platform variants in `artifacts`.
- The tool checks input uniqueness, exact current pins, numeric order, lane and image identity, source URLs, and coupled entries.
- For fixed LTS and image lanes, use the first two numeric components for three-component or longer versions and the first component for two-component versions.
- For stable sources, select the numeric prefix supported by upstream, or `rolling` when upstream supports the current release rather than a fixed numeric series.
- Keep an explicitly declared version series and review the intervening release notes before updating across minor or major versions.
- For the official `redhat/ubi10-minimal` build tags in the `10.<minor>-<build>` form, keep the `10.<minor>` lane and compare the numeric build revisions.
- The tool does not fetch evidence or infer support, latest release, archive availability, or registry platform coverage.
- Leave a pin unchanged if evidence or the version format cannot support a reviewed plan.

## Check the update

From the repository root, run the manifest queries on the baseline and candidate for each affected target.
The following commands use HAProxy as an example.

```sh
go tool task manifest -- get-env haproxy
go tool task manifest -- get-official-version haproxy
go tool task manifest -- get-downloads haproxy
go tool task manifest -- get-release-files haproxy
```

Compare the rendered results to check that only the expected version substitutions changed.
Keep the download URL and filename templates, release files, and unrelated inputs intact unless upstream evidence shows the asset layout requires a template change.

Reuse passing environment-independent checks and independent reviews when their relevant inputs, toolchain, and reviewed behavior still match the candidate.
Use `pnpm install --frozen-lockfile` if the pinned dependencies are missing or stale.
Run `pnpm check` when the entire suite needs fresh evidence.
Otherwise, run only the individual contributor checks that need fresh evidence.
Keep the pre-commit and pre-push hooks enabled.

When a change affects build inputs, packaging, or runtime behavior, check each affected target with a nonpublishing snapshot.
Select the OS, architecture, and libc variant according to where the change can affect the build or runtime.
Run a focused runtime check if the snapshot leaves the changed behavior untested.
Use local snapshots or nonpublishing public [pull request build checks](../../../README.md#ci-behavior).
Reuse an existing snapshot when it covers the required platform and the candidate's build inputs.
For each required platform, confirm that the build used the resolved source archives, including valid cache hits.

For a local glibc snapshot, use configured Linux as shown below or the [Compose route](../../../README.md#local-container-builds) on macOS or Windows.

```sh
TAG=haproxy-local go tool task snapshot -- haproxy
go tool task manifest -- check-release haproxy dist/packages/haproxy-haproxy-local.tgz
```

Inspect the exported binaries, archive members, and checksum against the target contract using the local outputs or CI artifacts.
Use a separate checkout or preserve each snapshot before the next local build because packaging clears `dist/packages`.

Record each dependency's old and new values, lane, upstream support and release evidence, affected targets, and check results.
Distinguish fresh passes, reused evidence, failures, and checks that did not run.
Report required targets or platforms whose results lack supporting build evidence or artifacts.
Do not create tags or publish releases as part of dependency checks.
Dispatch only nonpublishing public CI when it is needed to check an affected platform.
Before merging when publication is out of scope, check that the main release selector has no targets to publish.
Do not merge if the selector would start a release.
