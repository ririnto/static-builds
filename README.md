# static-builds

Build and check static Linux binaries, then package selected files as release archives.
Choose a [target](#allowed-target-specific-variations) for its runtime requirements and build options.
The standard archive uses glibc, with a separate `-musl` archive.

## Prerequisites

- macOS and Windows: Docker Compose 2.17 or later with a Linux Docker daemon.
- Linux: a non-root account, the Go version in [go.mod](go.mod), `rootlesskit`, `runc`, subordinate UID and GID mappings, and unprivileged user namespaces.
- Contributor checks: [development tools](.github/CONTRIBUTING.md#contributor-checks).

Source downloads require upstream access and `curl`, which follows HTTPS redirects only.
The `wget` fallback requires `--max-redirect=0` (not supported by BusyBox wget) and `timeout` or `gtimeout` on macOS.
Set `DOWNLOAD_MAX_TIME` in seconds per attempt (default 300, minimum 0.001).

## Usage

Run commands from the repository root and specify a target each time.
Snapshots build local packages without publishing.

> [!CAUTION]
>
> Package one target at a time per checkout.
> Copy needed archives elsewhere before the next run clears `dist/packages/`.
> The exported binaries in `dist/<target>/` survive that cleanup.

### Local container builds

```sh
mkdir -p .cache dist
docker compose build build
docker compose run --rm build dnsmasq
```

Compose builds glibc by default, using `TAG=local`.
Choose musl with `SNAPSHOT_TASK=snapshot:musl docker compose run --rm build dnsmasq`.
Set `TAG=dnsmasq-local` to use the tag in the [offline package example](#build-and-package-without-publishing).

The [Compose configuration](compose.yaml) mounts the checkout read-only except for `.cache/` and `dist/`.
Create both directories with write access for the build user.
On Linux, set `BUILDER_UID=$(id -u)` when building the image if your UID differs from 1000.
Reuse the same UID with existing cache volumes.
Compose retains the process sandbox and needs no privileged mode, Docker socket or host networking.

> [!CAUTION]
>
> Use only trusted inputs in the rootless container, which relaxes seccomp and unmasks system paths.
> Keep host security controls enabled and consult the [rootless Docker guidance](https://github.com/moby/buildkit/blob/v0.34.2/docs/rootless.md#docker) for compatible profiles.

### Build configuration

On Linux, set `XDG_RUNTIME_DIR` to a private, writable directory for each concurrent daemon.

```sh
export BUILDCTL="go tool buildctl"
export BUILDKITD="go tool buildkitd"
TAG=nginx-local go tool task snapshot -- nginx
```

If pnpm tools are installed, `TAG=nginx-local pnpm build nginx` runs the same snapshot.
The default platform is `linux/amd64`.
Set `BUILDKIT_PLATFORM=linux/arm64` for ARM64.
Use a native worker or configure host emulation for cross-builds.
Vector supports amd64 only.

### Network and platform behavior

To isolate a build failure, download and export the target separately.

```sh
go tool task download -- dnsmasq
go tool task build -- dnsmasq --output type=local,dest=dist/dnsmasq --progress=plain
```

Use `build:musl` for a musl export or `snapshot:musl` to package it.
Pass [BuildKit client options](https://github.com/moby/buildkit) after the target.
Run `go tool task buildctl -- --help` for available options.
When overriding destinations, keep each target's mutable caches and exports separate.

`--opt force-network-mode=none` disables networking during Dockerfile `RUN` steps.
Host networking requires `--opt force-network-mode=host --allow network.host` and explicit daemon permission for `network.host`.

### Build and package without publishing

The glibc archive is `dist/packages/<target>-<tag>.tgz` and the musl archive ends in `-musl.tgz`.
Keep each archive with its `.sha256` file and the matching release manifest.

```sh
TAG=dnsmasq-local pnpm build dnsmasq
go tool task manifest -- get-release-files dnsmasq
go tool task manifest -- check-release dnsmasq dist/packages/dnsmasq-dnsmasq-local.tgz
```

The [package check](cmd/metadata/release.go) checks the digest and exact archive members without extracting or executing the contents.
A checksum is not a signature or verification of the upstream source.
To run offline, prepare the Go toolchain and module cache beforehand, then set `GOPROXY=off GOTOOLCHAIN=local`.
The compiled metadata tool can check an archive beside its `metadata.json` without Go.

To package existing exports without building again, use `TAG=dnsmasq-local go tool task goreleaser -- dnsmasq release --clean --snapshot --skip=publish,validate`.
Set `BUILD_LIBC=musl` before that command for musl exports.

### Running HAProxy binary image

```sh
docker run --rm \
  -v "$(pwd)/haproxy.cfg:/etc/haproxy/haproxy.cfg:ro" \
  haproxy-static:local -c -f /etc/haproxy/haproxy.cfg
```

## Project Structure

- [metadata.json](metadata.json): target versions, sources and package members.
- [Taskfile.yaml](Taskfile.yaml): build and check commands.
- [State machines](.github/state-machines.md): download locking and publication boundaries.

## Contributing

Follow the [contribution guide](.github/CONTRIBUTING.md).

## glibc variants

To export a glibc binary without packaging:

```sh
go tool task download -- dnsmasq
go tool task build:glibc -- dnsmasq --output type=local,dest=dist/dnsmasq-glibc
```

The verifier rejects ELF files that require a dynamic loader or shared library and checks the GNU ABI against the kernel baseline in [metadata.json](metadata.json).
Glibc builds check executable startup in UBI 10, CentOS 7 and Alpine without a glibc compatibility package.
Go targets disable CGO and Vector builds from Rust source for amd64.

Startup checks use the host kernel and do not establish service traffic, external name service behavior or compatibility with other kernels.
Statically linked glibc can still require shared modules for NSS lookups.
See the [historical static build experiments](https://github.com/ririnto/static-builds/issues/271) for that limitation.

## Developer Guide

### Dependency Updates

Manage source and image versions in [metadata.json](metadata.json).
Use the latest supported upstream LTS or stable release within the existing version lane, and verify the exact source archive or image tag.

```sh
go tool task manifest -- get-env nginx
go tool task manifest -- get-downloads nginx
```

Use release tags or maintained upstream branches rather than commit hashes and image digests.
Alpine builds stay on 3.23.x because musl 1.2.6 in Alpine 3.24 routes `pwrite()` through `pwritev2()`, which older kernels or seccomp profiles can reject.
See the [nginx issue](https://github.com/nginx/docker-nginx/issues/1059).

### Adding a New Target

1. Create its directory, `musl.Dockerfile`, `glibc.Dockerfile` and README.
2. Add a matching manifest key in [metadata.json](metadata.json), with the source versions, unique tag prefix and exact `release_files` paths.
3. Check executable permissions, static linking and startup inside the Dockerfile before copying the verified files into `scratch`.
4. Add the tag prefix to the [tag workflow](.github/workflows/release-from-tag.yml) because GitHub requires a static filter.
5. Check the tag mapping with `go tool task manifest -- get-target-from-tag <tag>` and run a [nonpublishing snapshot](#build-and-package-without-publishing).
6. Document target-specific runtime requirements and exceptions.

### Allowed Target-Specific Variations

- [nginx](nginx/README.md)
- [nginx-upstream-healthcheck](nginx-upstream-healthcheck/README.md)
- [apache-exporter](apache-exporter/README.md)
- [apache-httpd](apache-httpd/README.md)
- [coredns](coredns/README.md)
- [vector](vector/README.md)
- [haproxy](haproxy/README.md)
- [dnsmasq](dnsmasq/README.md)
- [monit](monit/README.md)
- [node-exporter](node-exporter/README.md)

### Contributor checks

Run `pnpm check` after setting up [contributor tooling](.github/CONTRIBUTING.md#contributor-checks).
Behavior changes to the custom healthcheck module require separate runtime evidence.

### Formal verification

See the [branch download model](.claude/skills/formal-verification/references/branch-download/README.md) for its lock ownership guarantees.

## Release Process

### Release Tag Format

Automatic release tags use `<prefix>-<version>`.
For a packaging revision, use `<prefix>-<version>-<suffix>` with the official version in the manifest.

```sh
prefix=$(go tool task manifest -- get-tag-prefix nginx) &&
  version=$(go tool task manifest -- get-official-version nginx) &&
  go tool task manifest -- get-target-from-tag "$prefix-$version-0.2.7-1"
```

The command checks the proposed tag without creating it.
The longest matching target prefix wins.
GHCR image publication requires a tag up to 128 ASCII characters, starting with a letter, digit or underscore and containing only letters, digits, underscores, periods or dashes.

### Automatic GitHub Releases

[Release From Main](.github/workflows/release-from-main.yml) selects targets on `main` pushes that have no matching remote tag for their upstream version, including packaging revision tags.
Jobs queue by target and version and recheck the tag before building and publishing.
An existing tag excludes automatic publication even when assets are incomplete.
Check the release and image before recovering a partial publication.
An explicit tag-triggered run can rebuild an existing tag whose commit contains the dispatch workflow.

### Creating a GitHub Release from a Tag

Push a version tag or packaging revision tag to GitHub only after checking the [tag mapping](#release-tag-format), the target's snapshot packages and publication permissions.
Re-pushing or rerunning an existing release tag replaces its assets.
Use a new packaging revision tag to keep existing download bytes unchanged.

> [!WARNING]
>
> Pushing a release tag starts publication.
> Use a snapshot for a dry run.

## How It Works

Task downloads sources, builds with rootless BuildKit and packages the files listed in the manifest using GoReleaser.
Separate build and publication jobs check the archives before uploading them without rebuilding.
GitHub names glibc release assets `<upstream-version>.tgz` and `<upstream-version>.tgz.sha256`, and musl assets `<upstream-version>-musl.tgz` and `<upstream-version>-musl.tgz.sha256`.
Earlier releases may contain musl in an unqualified archive.
See the [release workflow](.github/workflows/template-release.yml) and [GoReleaser configuration](.goreleaser.yaml).

## CI Behavior

The [musl](.github/workflows/check-builds.yml) and [glibc](.github/workflows/check-glibc.yml) pull request checks build affected targets on native amd64 and arm64 runners.
An individual Dockerfile selects its libc variant, other target inputs select both, and shared inputs select all affected targets.
Vector runs on amd64 only.
Jobs upload snapshot packages and glibc OCI images without publishing.

Tag releases scan exported files with Trivy, publish both package variants and publish the glibc amd64 image for eligible tags as `ghcr.io/ririnto/static-builds/<target>:<tag>`.
Inspect both destinations before recovering a partial publication.

## GitLab CI

Set the project's custom CI/CD configuration path to [.gitlab-ci.yaml](.gitlab-ci.yaml).
Keep [templates/static-release.yml](templates/static-release.yml) at its current path for component discovery.
Set `GITLAB_PACKAGE_RUNNER_TAG` when a compatible runner is needed.

A push to the default branch checks every target in [metadata.json](metadata.json) against the GitLab Generic Package Registry.
GitLab builds both libc variants for each missing or incomplete upstream version and publishes them in a separate job.
A complete version skips the build even if the source changed.
A registry lookup failure stops pipeline generation.

Other branch pushes offer manual builds for affected targets.
If Git cannot recover the previous commit or you start a branch pipeline from the GitLab UI, you can build any target.
Manual builds keep their artifacts in CI and never publish.
The package name is `<target>-<version>` on the default branch and `<target>-<version>-beta` elsewhere.
Tag pushes and merge request events do not start additional pipelines.

### GitLab package files

Download files from `${CI_API_V4_URL}/projects/${CI_PROJECT_ID}/packages/generic/<target>/<version>/<filename>`.
Use the metadata target name and the official upstream version.
Older versions with a target prefix occupy separate registry paths.

A complete version contains all four files.

- `<version>.tgz`
- `<version>.tgz.sha256`
- `<version>-musl.tgz`
- `<version>-musl.tgz.sha256`

Each published checksum names its archive so you can run `sha256sum -c` with the checksum file in the download directory.
The publisher uses `CI_JOB_TOKEN` to read the registry and upload missing files.
If publication stops partway through, [retry with the original artifacts](.github/CONTRIBUTING.md#gitlab-package-recovery).
