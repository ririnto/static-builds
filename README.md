# static-builds

Build statically linked binaries with Docker multi-stage builds for portable, minimal container deployments.

## Features

- Link binaries statically with musl libc.
- Use Docker BuildKit to cache multi-stage builds.
- Verify artifacts in Docker Hub `redhat/ubi10-minimal` stages and export them from a `scratch` stage.
- Add build targets using the shared directory structure.
- Track build configuration in `metadata.json`.

## Prerequisites

Local container builds require Docker Compose 2.17 or later and access to a running Linux Docker daemon.
The Compose tooling image supplies Go, `curl`, and rootless BuildKit, so Go does not need to be installed on the host.
Direct rootless builds and contributor checks still require the Go version declared in `go.mod`.
Local builds and both CI hosts use [.goreleaser.yaml](.goreleaser.yaml) to orchestrate building, metadata-selected files, archiving, SHA-256 checksums, and release publication.
See the [state machine inventory](.github/state-machines.md), [Taskfile](Taskfile.yaml), [download command](cmd/download/main.go), and [metadata command](cmd/metadata/main.go).

Install `curl` to download target sources and allow network access to their upstream hosts.
The downloader configures `curl` to follow only HTTPS redirects.
When `curl` is unavailable, `wget` can download direct HTTPS URLs with redirects disabled.
The `wget` fallback requires `--max-redirect=0`, which BusyBox `wget` does not support.
The `wget` fallback also requires GNU Coreutils or BusyBox `timeout`, or GNU Coreutils `gtimeout` on macOS, to enforce the per-attempt wall-clock deadline.
`DOWNLOAD_MAX_TIME` sets the per-attempt download limit in decimal seconds and defaults to 300 seconds.
Use a value of at least `0.001` seconds, with a dot as the decimal separator for fractional values.
Target download URLs and build arguments come from [metadata.json](metadata.json).
A clean build also requires builder network access to image registries and each target's package or language dependency repositories.
For example, the [nginx Dockerfile](nginx/Dockerfile) installs Alpine build packages.
The [CoreDNS Dockerfile](coredns/Dockerfile) also compiles Go code, which can require access to Go module sources.

Direct builds require a configured native Linux host with `rootlesskit`, `runc`, subordinate UID/GID mappings, and permission to create unprivileged user namespaces.
Run them as a non-root user.
macOS and Windows hosts use Compose.
Go manages both BuildKit client and daemon through `go.mod`.
GitHub installs distribution-packaged `rootlesskit`, `uidmap`, and `runc` without changing runner security settings.
The selected worker must support local filesystem export, cache import/export, and execution of `BUILDKIT_PLATFORM`, which defaults to `linux/amd64`.
Use a native worker or separately configured emulation when the worker architecture differs from the selected platform.
The Taskfile forwards explicit output, cache and network arguments from its caller without selecting a cache backend.

The root Go module manages these tools for local commands, GitHub Actions, GitLab CI, and Compose:

- Task
- shfmt
- Jsonnet
- jsonnetfmt
- golangci-lint
- NilAway
- GoReleaser
- buildctl
- buildkitd

The pnpm version declared in `package.json` provides equivalent package-script entrypoints.
Target compilers are installed in Dockerfile stages, so they are not host prerequisites.

## Usage

```sh
go tool task
go tool task download -- nginx
TAG=nginx-local pnpm build nginx
```

Set the target argument and `TAG` for packaging, and pass GoReleaser arguments after Task's `--` separator.
Run these commands from the repository root.
The equivalent pnpm commands are:

```sh
pnpm run tasks
pnpm download nginx
TAG=nginx-local pnpm build nginx
```

The direct Task build requires an explicit `--output` argument to export artifacts.
BuildKit exports final binaries directly to `dist/<target>/`.
GoReleaser writes archives and checksum files as `dist/packages/<target>-<tag>.tgz` and the matching `.tgz.sha256`.
Run one release at a time per checkout.
`--clean` replaces only `dist/packages`, so preserve any older packages needed before packaging again.
The pnpm build script runs download, build, and nonpublishing packaging in order.

### Independent targets

Each target owns the following:

- Dockerfile inputs
- Downloaded archives
- Mutable build caches
- Exported installation
- Release-file selection
- Package names
The build task uses the repository context directly.
`.dockerignore` excludes generated output, private tooling state, and lock or partial-download files.
The Dockerfile channel points directly at the selected target directory.
No temporary context copy or cleanup is needed.
Neither nginx target reads these files from the other:

- Configuration
- Account files
- Examples
- Binaries
- Packages
Both compile their own NGINX, njs, QuickJS-NG, and VTS sources using their own metadata entry.
Common base images and the Go tools remain reusable infrastructure, not artifacts produced by another target.
Explicit output or cache overrides must use different destinations when building different targets.

### Local container builds

Run a one-shot rootless build from the repository root:

```sh
mkdir -p .cache dist
docker compose build build
docker compose run --rm build dnsmasq
```

Replace `dnsmasq` with the required target.
The service defaults to a nonpublishing GoReleaser snapshot with `TAG=local`.
Set `TAG=dnsmasq-local` when passing the `dnsmasq` target to name the archive `dist/packages/dnsmasq-dnsmasq-local.tgz` and checksum `dist/packages/dnsmasq-dnsmasq-local.tgz.sha256`.

> [!IMPORTANT]
>
> Pass an explicit target to the build service.

- Final binaries: `dist/<target>/`
- Packages: `dist/packages/`
- Downloads and explicit local caches: `.cache/`

The checkout is read-only inside the service except for the cache and distribution directories.
Named volumes retain the Go tool module cache, Go tool compilation cache, and BuildKit state.
The service does not mount the Docker socket, publish ports, use host networking, or run in privileged mode.

The image starts from `golang:alpine` and runs the upstream daemonless BuildKit script as a non-root user.
The tooling image reuses architecture-specific APK download caches while refreshing repository indexes whenever its package installation step runs.
Its native snapshotter avoids a FUSE device, and its default process sandbox remains enabled.
Following the [BuildKit rootless Docker configuration](https://github.com/moby/buildkit/blob/v0.34.2/docs/rootless.md#docker), Compose relaxes seccomp and masked system paths inside this dedicated build container.

> [!CAUTION]
>
> Only run trusted build inputs in this container because these settings reduce its isolation.

An AppArmor-enabled Docker host additionally needs a compatible rootless AppArmor profile configured by its administrator.
Do not disable host security controls to work around a runner denial.

The builder itself runs on the Docker host's native architecture.
`BUILDKIT_PLATFORM` selects the target artifact architecture, not the architecture of the rootless daemon.
For example, `BUILDKIT_PLATFORM=linux/arm64 docker compose run --rm build dnsmasq` builds an arm64 target when its dependencies support that platform.
Building a different architecture requires working emulation in the Docker host.
The `vector` target currently selects a fixed x86_64 upstream archive.

On native Linux, the bind-mounted directories must be writable by the image's user, whose default UID is 1000.
Set `BUILDER_UID=$(id -u)` when building the tooling image if the host uses another non-root UID.
Keep that UID consistent when reusing the named cache volumes.
The container does not recursively change ownership of the checkout.
Go VCS stamping is disabled for container tooling because a linked worktree's Git directory may be outside the mounted source tree.

### Build configuration

The build driver accepts BuildKit options as direct CLI arguments.
GoReleaser only packages files that the build caller has already exported.
Its `dist` directory is `dist/packages`, so `--clean` does not delete binaries under `dist/<target>`.

| Variable | Default | Values and purpose |
| --- | --- | --- |
| `TAG` | None (`local` in Compose) | Name the archive. |
| `BUILDKIT_PLATFORM` | `linux/amd64` | Select a target platform supported by the builder, such as `linux/arm64`. |

Cache import and export are caller policy, not Taskfile defaults.

- Compose accepts local cache options after the target argument.
- GitLab explicitly passes local cache options.
- GitHub release jobs use target-scoped GHA cache options.
- Validation jobs use separate target/architecture GHA scopes.

Build invocation examples:

- `TAG=nginx-local pnpm build nginx`
- `BUILDKIT_PLATFORM=linux/arm64 TAG=nginx-local pnpm build nginx`
- `TAG=dnsmasq-local pnpm build dnsmasq` on a configured native Linux host.

### Network and platform behavior

Each caller runs these commands in order:

1. `go tool task download -- <target>` resolves and downloads sources.
2. `go tool task build -- <target> <buildctl options>` builds from those sources.
3. `go tool task goreleaser -- <target> <arguments>` packages the exported files.
Compose and CI configure the daemon command, native snapshotter, persistent state path, and runtime directory.
BuildKit uses the repository context filtered by `.dockerignore`, including exclusions for lock and partial-download files.
Direct Linux callers must set `XDG_RUNTIME_DIR`, `BUILDCTL="go tool buildctl"`, and `BUILDKITD="go tool buildkitd"` before invoking the build.
Use a distinct `XDG_RUNTIME_DIR` for concurrent direct builds because the daemon uses a fixed socket path beneath it.
Go compiles its managed tools on demand.
CI and Compose configure the upstream connection retry budget to allow a cold Go cache without separate preparation commands.
Existing `BUILDKITD_FLAGS` remain available for explicitly configured host requirements.
GitLab retains its documented process-sandbox exception.
Pass `--opt force-network-mode=none` directly to disable RUN-step networking.
Host networking uses `--opt force-network-mode=host --allow network.host` and a daemon explicitly configured to allow `network.host`.
The Task driver does not grant entitlements automatically.
The build does not automatically configure a Linux VM or cross-platform emulation.
A build always requires an explicit target argument.
The nginx commands in this document are examples, not defaults.
For low-level troubleshooting only, bypass GoReleaser with `go tool task build -- dnsmasq --output type=local,dest=dist/dnsmasq --progress=plain`.
This driver command accepts extra BuildKit client flags but does not select release files, archive them, generate checksums, or publish releases.
Tool tasks also pass arguments through: `go tool task jsonnetfmt -- -i` formats the built-in pipeline file.
`go tool task buildctl -- --help` exposes the same Go-managed BuildKit client used by the build task.
`go tool task goreleaser -- <target> <arguments>` runs the shared build and release configuration in [.goreleaser.yaml](.goreleaser.yaml).

### Build and package without publishing

Build one target, select only its metadata-listed release files, and create its archive and checksum without publishing:

```sh
TAG=dnsmasq-local pnpm build dnsmasq
```

GoReleaser writes `dist/packages/<TARGET>-<TAG>.tgz` and `dist/packages/<TARGET>-<TAG>.tgz.sha256`.
The command cleans the shared GoReleaser output directory.
Run one release per checkout and copy packages you want to keep elsewhere first.
Each archive has a `.sha256` sidecar containing its SHA-256 checksum, not a cryptographic signature.
The sidecar contains exactly 64 hexadecimal characters, with no filename or trailing newline.
These checksums describe the distributed archive and do not enforce checksums on downloaded upstream sources.

To verify the example archive, run the following command from the repository root.
Set `archive` to the path to your `.tgz` file if you used a different target or tag.

```sh
(
  set -e
  archive=dist/packages/dnsmasq-dnsmasq-local.tgz
  digest=$(shasum -a 256 <"$archive")
  printf '%s' "${digest%% *}" | cmp - "$archive.sha256"
)
```

The command exits with status `0` when the digests match and a nonzero status otherwise.

Snapshot mode neither creates a tag nor publishes a release.
Packaging entrypoints enable verbose output and use a six-hour GoReleaser timeout.
Use `--timeout` to choose a different limit, and remember that this cannot extend a CI runner or project timeout.
Publication-only jobs remain non-verbose and skip archive creation.
Verbose Git diagnostics can include credentialed remote URLs, so do not save or share unredacted logs from local credentialed checkouts.

GoReleaser OSS handles [archive checksums](https://goreleaser.com/customization/package/checksum/) and [GitHub or GitLab releases](https://goreleaser.com/customization/publish/scm/).
The caller invokes the rootless BuildKit task before packaging.
Task owns the low-level BuildKit invocation, while target Dockerfiles remain authoritative for compilation and artifact verification.
GoReleaser filters the metadata-listed files from the build output into the archive and generates its checksum.
Its mixed-language targets do not use GoReleaser's native Go builder or the Pro-only prebuilt builder.
The Task entrypoint supplies the metadata file list as `RELEASE_FILES` and forwards arguments to GoReleaser.

Both hosts run explicit download, build, and package commands in sequence.
Their separate publication jobs receive the built archive, set `RELEASE_ARCHIVE` to its preserved copy, and run GoReleaser with `--skip=archive,validate` to recompute the checksum and publish.
No build command runs under publishing credentials.
GitLab branch jobs use the same nonpublishing snapshot flow and retain artifacts without creating GitLab Releases.
GitLab release-tag pipelines build one manifest-selected target, then publish its archive and checksum in a separate GoReleaser job.
The publisher uses the existing `CI_JOB_TOKEN` with [GoReleaser's job-token authentication](https://goreleaser.com/customization/publish/scm/gitlab/) and stores assets in the Generic Package Registry.
It selects GitLab explicitly with `GORELEASER_FORCE_TOKEN=gitlab`, reads the repository from the GitLab checkout's origin, and uses `CI_API_V4_URL` and `CI_SERVER_URL` for the API and download host.
No persistent token is configured and no build is repeated in the publisher.
The triggering user must already have permission to publish the release and access any protected tag, and the project must allow package uploads.
Select only one release provider per invocation, and do not use a GitLab draft release as a nonpublishing test because GitLab has no draft-release mode.

### Running haproxy binary image

```bash
docker run --rm \
  -v "$(pwd)/haproxy.cfg:/etc/haproxy/haproxy.cfg:ro" \
  <image> -c -f /etc/haproxy/haproxy.cfg
```

## Project Structure

```text
.
+-- metadata.json           # Canonical build/release metadata
+-- Taskfile.yaml           # Repository task entrypoints
+-- compose.yaml            # Local Go and rootless BuildKit environment
+-- go.mod                  # Go commands and toolchain tools
+-- go.sum                  # Go module checksums
+-- .gitlab-ci.yaml         # GitLab CI configuration
+-- cmd/                    # Source download and manifest query commands
|   +-- download/           # Source download command
|   +-- metadata/           # Manifest/version metadata query command
+-- internal/               # Shared manifest parser
+-- .github/workflows/      # Release and contributor workflows
+-- .gitlab/ci/             # GitLab child pipeline generator
+-- templates/              # GitLab CI components
|   +-- static-release.yml
+-- .cache/                 # Reusable build and source caches (gitignored)
|   +-- downloads/          # Source archives and transfer locks
|   +-- build/<target>/     # GoReleaser intermediate binaries
+-- dist/                   # Build outputs (gitignored)
|   +-- packages/
|   |   +-- <target>-<tag>.tgz
|   |   +-- <target>-<tag>.tgz.sha256
|   +-- <target>/           # Direct Task build output
+-- nginx/                  # nginx Dockerfile and scripting examples
+-- <target>/               # Build target directory
    +-- Dockerfile          # Multi-stage build definition
    +-- ...
```

## Contributing

Follow the [contribution guide](.github/CONTRIBUTING.md) for documentation style, validation, commit bodies, issues, and pull requests.

## Developer Guide

### Dependency Updates

`metadata.json` defines source versions and build image versions for every target.
Each target's `env` declares `"UBI10_MINIMAL_VERSION": "10.3-1795002774"`.
The Taskfile `build` task reads it with `go tool task manifest -- get-env <target>` and passes it to BuildKit as `--opt build-arg:UBI10_MINIMAL_VERSION=10.3-1795002774`.
Each Dockerfile declares `ARG UBI10_MINIMAL_VERSION` and consumes the value in `FROM redhat/ubi10-minimal:${UBI10_MINIMAL_VERSION} AS verify`.
The registry-implicit `redhat/ubi10-minimal` reference resolves through Docker Hub.
Use the latest supported LTS release when upstream provides an LTS series.
Use the supported stable release when upstream does not provide an LTS series.
For nginx, follow the stable release series.
Use release tags for source archives and dependency references.
Use a maintained upstream branch when no suitable release tag exists.
Do not pin dependencies with commit hashes or container image digests.
The downloader refreshes branch archives on every call and reuses cached release archives.
Concurrent branch downloads use a lock for each destination.
Lock waits stop after 60 seconds.
Run `TAG=<target>-local pnpm build <target>` for each affected target before creating release tags.

Upstream projects use different support policies.
The following policies guide version selection.

| Dependency | Upstream Policy |
| --- | --- |
| HAProxy | Select the latest supported [LTS branch](https://www.haproxy.org/). |
| Abseil | Select the latest supported [LTS release](https://abseil.io/about/releases). |
| nginx | Select the [stable release series](https://nginx.org/en/download.html). |
| Go | Select a stable release covered by the [Go support policy](https://go.dev/doc/devel/release#policy). |
| Alpine | Select a stable branch covered by the [repository support policy](https://alpinelinux.org/releases/). |
| Red Hat UBI | Select a supported version of the UBI minimal image. |
| Other dependencies | Select stable releases when upstream provides no LTS series. |

Alpine builds use `3.23.x` to retain compatibility with older container hosts.
Alpine 3.24 uses musl 1.2.6, which routes `pwrite()` through `pwritev2()`.
Older kernels may lack that syscall, and older seccomp profiles may block it.
On affected hosts, nginx can fail to write its PID file and exit at startup, as reported in [nginx/docker-nginx #1059](https://github.com/nginx/docker-nginx/issues/1059).
The exact image tag is set in [metadata.json](metadata.json).

GitHub jobs use `ubuntu-latest` for amd64 and `ubuntu-24.04-arm` for native arm64 builds.
GitLab child pipelines select the release component through `CI_COMMIT_REF_NAME`, which names the current branch or tag.
The parent job expands the complete component reference before generating the child pipeline.

`.github/dependabot.yaml` checks GitHub Actions weekly.
It groups action updates into one pull request.
Dependabot does not update the custom version fields in `metadata.json`.
Docker image tags come from that metadata through build arguments, so Dependabot cannot resolve them from the Dockerfiles.
Update those values, GitLab CI dependencies, and the Markdown schema reference manually.

### Target Structure

Each target must follow this structure:

```text
<target>/
+-- Dockerfile        # Multi-stage build definition (required)
+-- README.md         # Target-specific documentation (optional)
```

### Adding a New Target

1. Create target directory: Create a new directory named after your target (e.g., `your-target/`).

2. Add centralized metadata: Register the target in `metadata.json`:

   ```json
   {
     "your-target": {
       "tag_prefix": "your-target",
       "version_env_var": "YOUR_TARGET_VERSION",
       "release_files": [
         "bin/your-target"
       ],
       "env": {
         "ALPINE_VERSION": "3.23.x",
         "YOUR_TARGET_VERSION": "1.0.0"
       }
     }
   }
   ```

3. Create Dockerfile: Implement a multi-stage build:

   ```dockerfile
   ARG ALPINE_VERSION

   # Build stage
   FROM alpine:${ALPINE_VERSION} AS build
   ARG YOUR_TARGET_VERSION
   ADD ".cache/downloads/your-target/your-target-${YOUR_TARGET_VERSION}.tar.gz" /build/
   # ... build steps ...

   # Verify built artifacts in a Dockerfile stage before export.
   FROM build AS verify
   RUN /your-target --version

   # Final stage
   FROM scratch
   COPY --from=verify /your-target /target/your-target
   ENTRYPOINT ["/target/your-target"]
   ```

4. Add download metadata: Define each upstream resource directly in `metadata.json`:

   ```json
   {
     "your-target": {
       "downloads": [
         {
           "url": "https://example.com/your-target-{YOUR_TARGET_VERSION}.tar.gz",
           "name": "your-target-{YOUR_TARGET_VERSION}.tar.gz"
         }
       ]
     }
   }
   ```

5. Verify: Targets are loaded from `metadata.json`.

6. Extend the tag trigger filter in [.github/workflows/release-from-tag.yml](.github/workflows/release-from-tag.yml) with the target's `tag_prefix` followed by `-*`.
   The `resolve-target` job derives target selection from `metadata.json` through `go tool task manifest -- get-target-from-tag <tag>`.
   The tag workflow selects the target by its manifest-defined prefix.
   Keep that resolution job and its reusable release call unchanged.
   Release file selection and official versions also come from `metadata.json`.

   ```yaml
   on:
     push:
       tags:
         - 'your-target-*'
   ```

   Add this filter to the existing `on.push.tags` list rather than replacing the caller workflow.

7. Validate: Run `TAG=your-target-local pnpm build your-target` to verify the download and build flow works.

### Allowed Target-Specific Variations

Targets share the same root contract, but some targets vary in builder image, release contents, or runtime packaging.

- Document approved target-specific variations in that target's `README.md`.
- Keep the root `README.md` focused on shared repository behavior.
Use the documented profiles for these targets rather than treating their differences as undocumented exceptions:

- [`nginx`](nginx/README.md)
- [`nginx-upstream-healthcheck`](nginx-upstream-healthcheck/README.md)
- [`apache-exporter`](apache-exporter/README.md)
- [`apache-httpd`](apache-httpd/README.md)
- [`coredns`](coredns/README.md)
- [`vector`](vector/README.md)
- [`haproxy`](haproxy/README.md)
- [`dnsmasq`](dnsmasq/README.md)
- [`monit`](monit/README.md)
- [`node-exporter`](node-exporter/README.md)

### Best Practices

- Security hardening: Use static PIE builds (`-fPIE -pie`).
- Outputs: Verify built artifacts in Dockerfile stages before exporting them without separate verification scripts.
- Caching: Use `--mount=type=cache` for Alpine/DNF caches.
- Documentation: Document approved target-specific variations in each target `README.md`.
- Version variables: Follow naming convention `{TARGET}_VERSION` for consistency inside `metadata.json`.

### musl 없는 정적 빌드 후보

Docker Desktop의 동일한 arm64 Linux 커널에서 정적 바이너리의 ELF와 배포판별 시작을 확인했다.
별도 커널, 별도 하드웨어, 장시간 서비스 실행, 네트워크 질의 및 GitHub 호스티드 러너 실행은 검증 범위 밖이다.
릴리스 빌드는 기본적으로 `linux/amd64`를 사용하며 Build Validation은 amd64와 arm64에서 각 아키텍처의 스냅샷을 빌드한다. [Build Validation](.github/workflows/validate-builds.yml) · [GitHub 호스티드 러너](https://docs.github.com/en/actions/reference/runners/github-hosted-runners)

2026-10-12 UTC에 `linux/amd64` 정적 대상 아홉 개의 빌드와 패키지 파일 목록을 확인했다.
새로 내보낸 nginx-upstream-healthcheck 바이너리는 독립 실행 스위트를 통과했고 수명 주기 회귀 검사 24건도 통과했다.
당시 대상 버전, 명령, 범위는 원래 검증 기록에 있다. [이슈 #47](https://github.com/ririnto/static-builds/issues/47) · [PR #50 검증 기록](https://github.com/ririnto/static-builds/pull/50)

C 라이브러리별 빌드를 추가하는 대상은 해당 대상 디렉터리에 `musl.Dockerfile`과 `glibc.Dockerfile`을 둔다.
빌드 명령, 워크플로 및 참조 경로에는 사용하는 Dockerfile 이름을 명시한다.
배포판 버전별 검증은 같은 멀티스테이지 빌드에 배포판당 한 스테이지로 둔다.
기존 빌드 설정은 `GO_VERSION=1`, `GOLANG_IMAGE_TAG=1-alpine`, `ALPINE_VERSION=3.23.8`, `UBI10_MINIMAL_VERSION=10.3-1795002774`를 유지한다.

Apache Exporter는 [`musl.Dockerfile`](apache-exporter/musl.Dockerfile)에서 `CGO_ENABLED=0`으로 빌드한다.
[`glibc.Dockerfile`](apache-exporter/glibc.Dockerfile)은 내보낸 같은 바이너리를 배포판별 스테이지에서 네트워크 없이 `--version`으로 실행한다.
PR의 amd64 및 arm64 빌드와 태그의 amd64 빌드는 [검증 액션](.github/actions/verify-runtime-matrix/action.yml)의 7개 이미지에서 실행이 성공한 뒤 패키징한다.

#### 후보와 빌드 결과

| 후보 | 공식 자료와 적용 | 종료 및 결과 |
| --- | --- | --- |
| Go 순수 빌드 | [cgo 문서](https://pkg.go.dev/cmd/cgo)의 `CGO_ENABLED=0` 설정으로 [Apache Exporter 1.1.3](https://github.com/Lusitaniae/apache_exporter/tree/v1.1.3)을 빌드했다. | 종료 코드 `0`으로 바이너리를 생성했다. |
| GCC와 glibc | [GCC 링크 옵션](https://gcc.gnu.org/onlinedocs/gcc/Link-Options.html#index-static-pie)의 `-static-pie`로 dnsmasq 2.93을 링크하고 [glibc 동적 로더 가이드](https://sourceware.org/glibc/manual/latest/html_node/Dynamic-Linker-Hardening.html)의 NSS 제약을 별도로 검사했다. | 종료 코드 `0`으로 바이너리를 생성했다. |
| Zig의 GNU 대상 | [교차 컴파일 안내](https://ziglang.org/learn/overview/)와 [Zig 0.17.1 배포 정보](https://ziglang.org/download/)를 따라 `aarch64-linux-gnu`에서 dnsmasq를 빌드했다. | `2`로 종료했으며 번들 libc의 정적 링크 단계에서 동적 링크가 필요하다는 오류가 났다. |
| Cosmopolitan libc | [툴체인 안내](https://github.com/jart/cosmopolitan/tree/4.0.2/tool/cosmocc)와 [4.0.2 릴리스](https://github.com/jart/cosmopolitan/releases/tag/4.0.2)의 arm64 컴파일러로 dnsmasq를 빌드했다. | `2`로 종료했으며 컴파일에 필요한 `netinet/in_systm.h`가 없었다. |
| Rust의 정적 C 런타임 | [Rust 링크 문서](https://doc.rust-lang.org/reference/linkage.html#static-and-dynamic-c-runtimes), [arm64 GNU 대상 문서](https://doc.rust-lang.org/rustc/platform-support/aarch64-unknown-linux-gnu.html), [Vector 0.62.0 설정](https://github.com/vectordotdev/vector/blob/v0.62.0/.cargo/config.toml)의 `-rdynamic`을 참고해 `crt-static`을 시험했다. | `101`로 종료했으며 `ring v0.17.14`의 빌드에 필요한 `aarch64-linux-gnu-gcc`가 없었다. |

Go 1.27.4의 빌드 정보에는 `CGO_ENABLED=0`과 `GOARCH=arm64`가 기록됐다.
GCC 15.2.0으로 컴파일한 dnsmasq는 Debian 11의 정적 라이브러리를 링크한 static PIE다.
두 ELF에 `INTERP`와 `NEEDED`가 없었고 `strace`에서 `execve`가 성공했다.
glibc 링커는 `getgrgid`, `getgrnam`, `getpwnam`, `getaddrinfo`의 NSS 경로에서 링크에 사용한 버전의 공유 라이브러리가 필요할 수 있다고 경고했다.

#### 소스와 빌더

빌더는 다음 arm64 매니페스트를 사용했다.
Go와 GCC 빌더는 원본과 플랫폼별 다이제스트가 같은 공개 미러에서 가져왔다. [Google Artifact Registry 공개 미러](https://cloud.google.com/artifact-registry/docs/pull-cached-dockerhub-images)
기록한 다이제스트는 실험 재현에 사용한다.

| 이미지 및 출처 | arm64 다이제스트 |
| --- | --- |
| `mirror.gcr.io/library/golang:1-alpine` | `sha256:e8e55b7bf3a0faeba720580aa7e4acc04d516e424a5b275eee4f55e98f28dffd` |
| `mirror.gcr.io/library/alpine:3.23.8` | `sha256:5dda816445facf5f7282dc7689a333278834c74265ba25db2e2eb90509e3a9dd` |
| `debian:11.11-slim` | `sha256:29e60bc6b8355ce47307cecadb843f25c9a1ee332ed8458039cc435262677bdc` |

다음 명령은 저장소 루트에서 실행한다.

```sh
(
  set -e
  mkdir -p .cache/issue-271
  cd .cache/issue-271
  gh api repos/Lusitaniae/apache_exporter/tarball/v1.1.3 > apache-exporter-1.1.3.tar.gz
  curl --fail --location --silent --show-error --output dnsmasq-2.93.tar.gz https://thekelleys.org.uk/dnsmasq/dnsmasq-2.93.tar.gz
  gh release download 4.0.2 -R jart/cosmopolitan -p cosmocc-4.0.2.zip -D .
  gh api repos/vectordotdev/vector/tarball/v0.62.0 > vector-0.62.0.tar.gz
)
```

#### Apache Exporter 1.1.3 순수 Go 빌드

```sh
docker run --rm --name static-builds-271-go-build --pull=missing --platform linux/arm64 --mount "type=bind,source=$PWD/.cache/issue-271,target=/evidence" mirror.gcr.io/library/golang:1-alpine@sha256:e8e55b7bf3a0faeba720580aa7e4acc04d516e424a5b275eee4f55e98f28dffd sh -ec '
  apk add --no-cache git binutils strace
  mkdir -p /build/apache_exporter-1.1.3
  tar -xzf /evidence/apache-exporter-1.1.3.tar.gz --strip-components=1 -C /build/apache_exporter-1.1.3
  cd /build/apache_exporter-1.1.3
  CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -a -tags netgo -trimpath -ldflags "-X github.com/prometheus/common/version.Version=1.1.3" -o /evidence/apache-exporter .
  go version -m /evidence/apache-exporter
  readelf -W -h /evidence/apache-exporter
  readelf -W -l /evidence/apache-exporter
  readelf -W -d /evidence/apache-exporter
  strace -qq -e trace=execve /evidence/apache-exporter --version
'
```

#### Debian 11 glibc sysroot

이전 호환성 기준에 맞춰 Debian 11에서 sysroot를 추출한다. [Debian 릴리스 목록](https://www.debian.org/releases/)
기본 `apt-get download libc6-dev linux-libc-dev libgcc-10-dev`는 보안 저장소의 패키지 두 개에서 HTTP 404를 받아 `100`으로 종료했다.
아래 명령은 `bullseye`의 패키지 버전을 지정해 `0`으로 종료했다.
APT는 `_apt`의 다운로드 디렉터리 접근 경고도 기록했다.

```sh
docker run --rm --name static-builds-271-debian-sysroot --pull=missing --platform linux/arm64 --mount "type=bind,source=$PWD/.cache/issue-271,target=/evidence" debian:11.11-slim@sha256:29e60bc6b8355ce47307cecadb843f25c9a1ee332ed8458039cc435262677bdc sh -ec '
  apt-get update
  mkdir -p /work /evidence/glibc-sysroot
  cd /work
  apt-get download -t bullseye libc6-dev=2.31-13+deb11u11 linux-libc-dev=5.10.223-1 libgcc-10-dev=10.2.1-6
  for deb in ./*.deb; do
    dpkg-deb -f "$deb" Package Version
    dpkg-deb -x "$deb" /evidence/glibc-sysroot
  done
  ls -l /evidence/glibc-sysroot/usr/lib/aarch64-linux-gnu/*crt*.o
'
```

#### dnsmasq 2.93의 GCC와 glibc 빌드

```sh
docker run --rm --name static-builds-271-gcc-build --pull=missing --platform linux/arm64 --mount "type=bind,source=$PWD/.cache/issue-271,target=/evidence" mirror.gcr.io/library/alpine:3.23.8@sha256:5dda816445facf5f7282dc7689a333278834c74265ba25db2e2eb90509e3a9dd sh -ec '
  apk add --no-cache build-base coreutils binutils strace
  mkdir -p /build
  tar -xzf /evidence/dnsmasq-2.93.tar.gz -C /build
  cd /build/dnsmasq-2.93
  sysroot=/evidence/glibc-sysroot
  libc=$sysroot/usr/lib/aarch64-linux-gnu
  gcc_lib=$sysroot/usr/lib/gcc/aarch64-linux-gnu/10
  headers="-nostdinc -isystem $(gcc -print-file-name=include) -isystem $sysroot/usr/include/aarch64-linux-gnu -isystem $sysroot/usr/include"
  hardening="-O2 -pipe -fPIE -fstack-protector-strong -fstack-clash-protection -ffunction-sections -fdata-sections -fno-delete-null-pointer-checks -fno-strict-overflow -fno-strict-aliasing -ftrivial-auto-var-init=zero -Wformat -Wformat=2 -Werror=format-security"
  startup="$libc/rcrt1.o $libc/crti.o $gcc_lib/crtbeginS.o"
  libs="-Wl,--start-group $libc/libc.a $gcc_lib/libgcc.a $gcc_lib/libgcc_eh.a -Wl,--end-group $gcc_lib/crtendS.o $libc/crtn.o"
  gcc -dumpfullversion
  make -j4 CC=gcc CFLAGS="$hardening $headers" LDFLAGS="-static-pie -nostdlib -Wl,-z,relro,-z,now,-z,noexecstack,-z,separate-code,--as-needed,--gc-sections $startup" LIBS="$libs" PREFIX=/out install
  install -m 755 /out/sbin/dnsmasq /evidence/dnsmasq-glibc
  readelf -W -h /evidence/dnsmasq-glibc
  readelf -W -l /evidence/dnsmasq-glibc
  readelf -W -d /evidence/dnsmasq-glibc
  strace -qq -e trace=execve,openat /evidence/dnsmasq-glibc -v
'
```

#### Zig 0.17.1의 GNU 대상

```sh
docker run --rm --name static-builds-271-zig-build --pull=missing --platform linux/arm64 --mount "type=bind,source=$PWD/.cache/issue-271,target=/evidence" mirror.gcr.io/library/alpine:3.23.8@sha256:5dda816445facf5f7282dc7689a333278834c74265ba25db2e2eb90509e3a9dd sh -ec '
  apk add --no-cache ca-certificates curl make pkgconf xz linux-headers
  mkdir -p /build/zig
  curl -fLsS --max-time 120 https://ziglang.org/download/0.17.1/zig-aarch64-linux-0.17.1.tar.xz -o /build/zig.tar.xz
  echo "a1546d5646eb184437918d6635ca6b762a0e889eac09cef720ee7a1ed3fe7795  /build/zig.tar.xz" | sha256sum -c
  tar -xJf /build/zig.tar.xz --strip-components=1 -C /build/zig
  tar -xzf /evidence/dnsmasq-2.93.tar.gz -C /build
  cd /build/dnsmasq-2.93
  /build/zig/zig version
  make -j2 CC="/build/zig/zig cc -target aarch64-linux-gnu" CFLAGS="-O2 -isystem /usr/include" LDFLAGS="-static" PREFIX=/out install
  install -m 755 /out/sbin/dnsmasq /evidence/dnsmasq-zig
'
```

#### Cosmopolitan 4.0.2의 arm64 대상

```sh
docker run --rm --name static-builds-271-cosmo-build --pull=missing --platform linux/arm64 --mount "type=bind,source=$PWD/.cache/issue-271,target=/evidence" mirror.gcr.io/library/alpine:3.23.8@sha256:5dda816445facf5f7282dc7689a333278834c74265ba25db2e2eb90509e3a9dd sh -ec '
  apk add --no-cache make pkgconf unzip
  mkdir -p /build/cosmo
  unzip -q /evidence/cosmocc-4.0.2.zip -d /build/cosmo
  tar -xzf /evidence/dnsmasq-2.93.tar.gz -C /build
  cd /build/dnsmasq-2.93
  /build/cosmo/bin/aarch64-unknown-cosmo-cc --version
  make -j2 CC=/build/cosmo/bin/aarch64-unknown-cosmo-cc CFLAGS="-O2" PREFIX=/out install
  install -m 755 /out/sbin/dnsmasq /evidence/dnsmasq-cosmo
'
```

#### Vector 0.62.0과 Rust 1.99.1의 GNU 대상

```sh
docker run --rm --name static-builds-271-rust-build --pull=missing --platform linux/arm64 --mount "type=bind,source=$PWD/.cache/issue-271,target=/evidence,readonly" mirror.gcr.io/library/alpine:3.23.8@sha256:5dda816445facf5f7282dc7689a333278834c74265ba25db2e2eb90509e3a9dd sh -ec '
  apk add --no-cache build-base ca-certificates curl git pkgconf perl cmake protobuf-dev clang
  mkdir -p /build/vector
  tar -xzf /evidence/vector-0.62.0.tar.gz --strip-components=1 -C /build/vector
  curl -fLsS --max-time 30 https://static.rust-lang.org/rustup/dist/aarch64-unknown-linux-musl/rustup-init -o /build/rustup-init
  chmod +x /build/rustup-init
  /build/rustup-init -y --no-modify-path --profile minimal --default-toolchain 1.99.1 --default-host aarch64-unknown-linux-musl --target aarch64-unknown-linux-gnu
  cd /build/vector
  CARGO_TARGET_AARCH64_UNKNOWN_LINUX_GNU_RUSTFLAGS="-C target-feature=+crt-static -C link-args=-rdynamic" timeout 180 /root/.cargo/bin/cargo +1.99.1-aarch64-unknown-linux-musl build --locked --release --target aarch64-unknown-linux-gnu --bin vector -j2
'
```

#### 배포판별 버전 명령

두 바이너리를 한 멀티스테이지 빌드의 일곱 검증 스테이지에 복사하고 각 스테이지에서 네트워크 없이 버전 명령을 실행했다.
배포판 스테이지는 Docker Hub의 다음 태그와 arm64 매니페스트를 사용했다.
원본 pull이 익명 한도로 거절되면 동일한 플랫폼 다이제스트를 확인한 후 Alpine과 CentOS는 `mirror.gcr.io/library`, Debian은 `public.ecr.aws/docker/library`의 같은 태그를 사용한다.
UBI 9는 같은 매니페스트를 제공하는 Red Hat의 `registry.access.redhat.com/ubi9/ubi-minimal`에서도 받을 수 있다.
원래 조사의 Amazon Linux 범위와 Alpine 릴리스 계열은 각 배포판의 공식 문서를 참고한다. [Amazon Linux 컨테이너](https://docs.aws.amazon.com/linux/al2023/ug/base-container.html) · [Alpine 릴리스 목록](https://alpinelinux.org/releases/) · [원래 조사](https://github.com/ririnto/static-builds/issues/271)

| 이미지 태그 | arm64 다이제스트 | Go 종료 | GCC/glibc 종료 | Zig | Cosmopolitan | Rust |
| --- | --- | --- | --- | --- | --- | --- |
| `centos:7.9.2009` | `sha256:73f11afcbb50d8bc70eab9f0850b3fa30e61a419bc48cf426e63527d14a8373b` | `0` | `0` | 미실행 | 미실행 | 미실행 |
| `redhat/ubi9-minimal:9.9-1796072640` | `sha256:93e9f6b2286cb214bbc381ca84d6ecbef43f23de9801be3417e0ff2840cac397` | `0` | `0` | 미실행 | 미실행 | 미실행 |
| `debian:9.13-slim` | `sha256:404a4dfcb3f7138cb9a422f620a3a2842a07c50ebf9fbf74bb869ce4f97e699c` | `0` | `0` | 미실행 | 미실행 | 미실행 |
| `debian:11.11-slim` | `sha256:29e60bc6b8355ce47307cecadb843f25c9a1ee332ed8458039cc435262677bdc` | `0` | `0` | 미실행 | 미실행 | 미실행 |
| `debian:13.8-slim` | `sha256:65d15c0ac2dd6639a130a05ffaf36b9d60697ef8d07125d79aecaaa9871bc97b` | `0` | `0` | 미실행 | 미실행 | 미실행 |
| `alpine:3.23.8` | `sha256:5dda816445facf5f7282dc7689a333278834c74265ba25db2e2eb90509e3a9dd` | `0` | `0` | 미실행 | 미실행 | 미실행 |
| `alpine:3.24.4` | `sha256:1829893486be257df5049ab3b7fc95afbd0fc09d89803cbc580bda1ba5386b29` | `0` | `0` | 미실행 | 미실행 | 미실행 |

Zig, Cosmopolitan, Rust는 바이너리를 확보하지 못해 배포판 실행을 건너뛰었다.
검증에 쓸 두 바이너리만 빌드 컨텍스트에 포함한다.
빌드는 배포판별 시작 시각과 종료 코드를 `.cache/issue-271/matrix`에 내보낸다.

```sh
(
  set -e
  printf '%s\n' '*' '!apache-exporter' '!dnsmasq-glibc' > .cache/issue-271/.dockerignore
  docker buildx build --platform linux/arm64 --no-cache --progress=plain \
    --output "type=local,dest=$PWD/.cache/issue-271/matrix" \
    --file - .cache/issue-271 <<'DOCKERFILE'
FROM scratch AS probe
COPY <<'SH' /probe
set -u
export TZ=KST-9
started=$(date '+%Y-%m-%d %H:%M:%S KST')
/usr/local/bin/apache-exporter --version
go_exit=$?
printf '%s Go %s / %s\n' "$1" "$started" "$go_exit" > /result
started=$(date '+%Y-%m-%d %H:%M:%S KST')
/usr/local/bin/dnsmasq-glibc -v
glibc_exit=$?
printf '%s GCC/glibc %s / %s\n' "$1" "$started" "$glibc_exit" >> /result
cat /result
test "$go_exit" -eq 0 && test "$glibc_exit" -eq 0
SH

FROM centos:7.9.2009@sha256:73f11afcbb50d8bc70eab9f0850b3fa30e61a419bc48cf426e63527d14a8373b AS centos7
COPY apache-exporter dnsmasq-glibc /usr/local/bin/
COPY --from=probe /probe /probe
RUN --network=none /bin/sh /probe centos7

FROM redhat/ubi9-minimal:9.9-1796072640@sha256:93e9f6b2286cb214bbc381ca84d6ecbef43f23de9801be3417e0ff2840cac397 AS ubi9
COPY apache-exporter dnsmasq-glibc /usr/local/bin/
COPY --from=probe /probe /probe
RUN --network=none /bin/sh /probe ubi9

FROM debian:9.13-slim@sha256:404a4dfcb3f7138cb9a422f620a3a2842a07c50ebf9fbf74bb869ce4f97e699c AS debian9
COPY apache-exporter dnsmasq-glibc /usr/local/bin/
COPY --from=probe /probe /probe
RUN --network=none /bin/sh /probe debian9

FROM debian:11.11-slim@sha256:29e60bc6b8355ce47307cecadb843f25c9a1ee332ed8458039cc435262677bdc AS debian11
COPY apache-exporter dnsmasq-glibc /usr/local/bin/
COPY --from=probe /probe /probe
RUN --network=none /bin/sh /probe debian11

FROM debian:13.8-slim@sha256:65d15c0ac2dd6639a130a05ffaf36b9d60697ef8d07125d79aecaaa9871bc97b AS debian13
COPY apache-exporter dnsmasq-glibc /usr/local/bin/
COPY --from=probe /probe /probe
RUN --network=none /bin/sh /probe debian13

FROM alpine:3.23.8@sha256:5dda816445facf5f7282dc7689a333278834c74265ba25db2e2eb90509e3a9dd AS alpine323
COPY apache-exporter dnsmasq-glibc /usr/local/bin/
COPY --from=probe /probe /probe
RUN --network=none /bin/sh /probe alpine323

FROM alpine:3.24.4@sha256:1829893486be257df5049ab3b7fc95afbd0fc09d89803cbc580bda1ba5386b29 AS alpine324
COPY apache-exporter dnsmasq-glibc /usr/local/bin/
COPY --from=probe /probe /probe
RUN --network=none /bin/sh /probe alpine324

FROM scratch AS results
COPY --from=centos7 /result /centos7.txt
COPY --from=ubi9 /result /ubi9.txt
COPY --from=debian9 /result /debian9.txt
COPY --from=debian11 /result /debian11.txt
COPY --from=debian13 /result /debian13.txt
COPY --from=alpine323 /result /alpine323.txt
COPY --from=alpine324 /result /alpine324.txt
DOCKERFILE
  cat .cache/issue-271/matrix/*.txt
)
```

#### ELF 판정 대조

`readelf` 판정은 정적 Apache Exporter에 `0`, `INTERP`가 있는 동적 BusyBox에 `1`을 반환했고 대조 명령은 `0`으로 종료했다.

```sh
docker run --rm --name static-builds-271-go-elf-control --pull=missing --platform linux/arm64 --mount "type=bind,source=$PWD/.cache/issue-271/apache-exporter,target=/artifact,readonly" mirror.gcr.io/library/golang:1-alpine@sha256:e8e55b7bf3a0faeba720580aa7e4acc04d516e424a5b275eee4f55e98f28dffd sh -ec '
  apk add --no-cache binutils
  check() {
    program_headers=$(readelf -W -l "$1") || return 1
    dynamic_entries=$(readelf -W -d "$1") || return 1
    if printf "%s\n" "$program_headers" | grep -w INTERP; then return 1; fi
    if printf "%s\n" "$dynamic_entries" | grep -F "(NEEDED)"; then return 1; fi
    return 0
  }
  set +e
  check /artifact
  good=$?
  check /bin/busybox
  bad=$?
  printf "apache-exporter=%s busybox=%s\n" "$good" "$bad"
  test "$good" -eq 0 && test "$bad" -eq 1
'
```

#### 공유 라이브러리 없는 루트의 NSS 파일 조회

빈 `/dev/urandom`을 둔 첫 검사는 난수 초기화에서 `5`로 종료했다.
난수 바이트를 제공한 재검사에서 `hosts: files`와 `/etc/hosts`를 구성했지만 등록된 이름과 누락된 이름이 모두 `1`을 반환했다.
재검사 명령도 `1`로 종료했으며 Debian 11로 링크한 dnsmasq의 라이브러리 없는 NSS 파일 조회는 확인되지 않았다.

```sh
docker run --rm --name static-builds-271-glibc-nss --pull=missing --platform linux/arm64 --network none --mount "type=bind,source=$PWD/.cache/issue-271/dnsmasq-glibc,target=/artifact,readonly" --entrypoint /bin/sh alpine:3.24.4@sha256:1829893486be257df5049ab3b7fc95afbd0fc09d89803cbc580bda1ba5386b29 -ec '
  mkdir -p /proof/etc /proof/dev
  cp /artifact /proof/dnsmasq
  cp /etc/passwd /etc/group /proof/etc/
  touch /proof/dev/urandom
  test -c /dev/urandom
  chroot /proof /dnsmasq --test --conf-file=/dev/null --server=localhost
'

docker run --rm --name static-builds-271-glibc-nss-recheck --pull=missing --platform linux/arm64 --network none --mount "type=bind,source=$PWD/.cache/issue-271/dnsmasq-glibc,target=/artifact,readonly" --entrypoint /bin/sh alpine:3.24.4@sha256:1829893486be257df5049ab3b7fc95afbd0fc09d89803cbc580bda1ba5386b29 -ec '
  mkdir -p /proof/etc /proof/dev
  cp /artifact /proof/dnsmasq
  cp /etc/passwd /etc/group /proof/etc/
  printf "hosts: files\npasswd: files\ngroup: files\n" >/proof/etc/nsswitch.conf
  printf "127.0.0.1 present.sb-test.invalid\n" >/proof/etc/hosts
  dd if=/dev/urandom of=/proof/dev/urandom bs=1024 count=1
  touch /proof/dev/null
  set +e
  chroot /proof /dnsmasq --test --conf-file=/dev/null --server=present.sb-test.invalid
  good=$?
  chroot /proof /dnsmasq --test --conf-file=/dev/null --server=absent.sb-test.invalid
  bad=$?
  printf "present=%s absent=%s\n" "$good" "$bad"
  test "$good" -eq 0 && test "$bad" -eq 1
'
```

### Contributor checks

Run `go tool task test` and `pnpm check` for the surviving Go commands and contributor tools.
Go lint uses `go tool task golangci-lint -- run ./...` checks, and shell formatting uses `go tool task shfmt -- -d` through Task.
Builds verify static linking with readelf and executable startup with strace, plus module, plugin, and feature listings in Dockerfile stages without per-target verify scripts or upstream functional test duplication.
Contributor checks do not establish runtime acceptance of the custom healthcheck module.

### Formal verification

The `BranchLock` statechart shows how the parent and transport hold the archive lock during a branch download, including after the parent exits.

![BranchLock statechart](.claude/skills/formal-verification/references/branch-download/statechart.svg)

Run `pnpm render:statecharts` to regenerate the SVG from the tracked Mermaid source.

## Release Process

### Creating a Release

Push a Git tag in the [release tag format](#release-tag-format) to start the release workflow.

Release tag event filters remain static in `.github/workflows/release-from-tag.yml` as required by GitHub.
Target selection and release-file selection use `metadata.json`.

### Steps to Release

1. Update versions: Edit the target entry in `metadata.json`:

   ```json
   {
     "your-target": {
       "env": {
         "YOUR_TARGET_VERSION": "2.0.0"
       }
     }
   }
   ```

2. Test build: Verify that build works locally:

   ```bash
   TAG=your-target-local pnpm build your-target
   ```

3. Commit version updates with a title and an explanatory body.
   In the editor, describe the reason, changes, actual verification results, and material limitations.

   ```bash
   git add metadata.json
   git commit
   ```

4. Create and push a release tag using the target's `tag_prefix` from `metadata.json`.

   ```bash
   git tag your-target-2.0.0-1
   git push origin your-target-2.0.0-1
   ```

5. CI automation: GitHub Actions automatically:
   - Maps the tag prefix to its target.
   - Runs Task to build the target, then GoReleaser to select release files, archive them, and generate SHA-256 checksums.
   - Scans for vulnerabilities (Trivy).
   - Uploads artifacts to GitHub Actions.
   - Publishes the existing `.tgz` archive and checksum with GoReleaser in a separate job.
   - Publishes the verified Linux amd64 image as `ghcr.io/ririnto/static-builds/<target>:<tag>` in a separate job when the release tag is also a valid container tag.

### Release Tag Format

Push release tags to each host where a release should be published.
GitHub and GitLab do not replicate tags or Releases automatically.
GitLab release publication depends on available CI capacity and a runner that supports the documented rootless build requirements.

Release tags use the format `<prefix>-<version>-<suffix>`.

- `prefix` is the component `tag_prefix` from `metadata.json`.
- The manifest command selects the longest matching prefix, so `nginx-upstream-healthcheck` takes precedence over `nginx`.
- `version` is the exact value named by the component's `version_env_var` in `metadata.json`.
- `suffix` is non-empty free-form text and can contain dashes and dots.
  The workflow treats the suffix as an opaque string.
  Tags that fail either GHCR requirement still publish binary releases:

  - Use only ASCII letters, digits, underscores, periods, and dashes.
  - Use at most 128 characters.

Valid examples:

- `coredns-1.15.0-1` has prefix `coredns`, version `1.15.0`, and suffix `1`.
- `nginx-1.30.7-0.2.7-1` has prefix `nginx`, version `1.30.7`, and suffix `0.2.7-1`.
- `nginx-upstream-healthcheck-1.30.7-0.2.7-1` resolves to the longer `nginx-upstream-healthcheck` prefix.

## How It Works

1. The caller runs `go tool task download -- <target>` to resolve source resources from `metadata.json`.
2. The build task invokes the upstream daemonless rootless BuildKit script to execute the multi-stage Dockerfile.
3. BuildKit exports binaries directly to the caller's explicit `--output` destination, conventionally `dist/<target>/`.
4. Each target verifies built artifacts in its Dockerfile before exporting its `scratch` stage.
5. GoReleaser selects the metadata-listed files directly from the build output and creates the archive and SHA-256 checksum.
6. Separate CI publication jobs use GoReleaser to publish the existing archive without rebuilding.

By default, Compose keeps BuildKit's internal state in the `buildkit-state` volume.
To use `.cache/<target>/` as an external cache, pass `--import-cache` and `--export-cache` with local cache options after the target argument.
GitHub release builds use the GitHub Actions cache backend with a separate scope for each target.
Compose and GitLab package builds use daemonless rootless BuildKit.

## CI Behavior

- Build-relevant pull requests run the [nonpublishing build validation workflow](.github/workflows/validate-builds.yml) for all metadata targets on native amd64 and all except the x86_64-only Vector target on native arm64.
- Each isolated job downloads, builds with Dockerfile verification, and packages a GoReleaser snapshot before uploading an architecture-named package artifact.
- Build validation uses read-only repository access and target/architecture-scoped GHA caches, without release credentials or shared release scopes, tag creation, or publication.
- Archive upload includes selected release files as a workflow artifact.
- GoReleaser creates one `.tgz` and SHA-256 checksum per tag during the build job, with publication handled separately.
- Tag push release uses unified workflow `.github/workflows/release-from-tag.yml`.
- Workflow automatically determines the target from tag pattern and calls reusable template `.github/workflows/template-release.yml`.
- Template builds the mapped target, scans for vulnerabilities, uploads the full `dist/<target>/` tree as an artifact, then uploads `${target}-${tag}.tgz` and `${target}-${tag}.tgz.sha256`.

Selected release contents:

- `nginx`: `sbin/nginx` with njs and VTS modules compiled in.
- `nginx-upstream-healthcheck`: `sbin/nginx` with upstream healthcheck, njs and VTS modules compiled in.
- Both nginx archives contain only the executable.
- The nginx image uses the upstream default configuration at `/config/nginx.conf`.
- The healthcheck image also loads HTTP snippets from `/config/conf.d/`.
- `haproxy`: `sbin/haproxy`
- `apache-exporter`: `bin/apache-exporter`
- `apache-httpd`: `bin/httpd`, `bin/rotatelogs`
- `coredns`: `coredns`
- `dnsmasq`: `sbin/dnsmasq`
- `vector`: `bin/vector`
- `monit`: `bin/monit`
- [`node-exporter`](node-exporter/README.md): `bin/node_exporter`, `LICENSE`, and `NOTICE`

## Logging Strategy

`apache-httpd` releases include both `bin/httpd` and `bin/rotatelogs` for piped logging support.

## GitLab CI

- Configure the GitLab project to use `.gitlab-ci.yaml` as its custom CI/CD configuration path after merge.
- The GitLab check job runs Go-managed contributor checks before automatic package pipeline generation.
- GitLab rejects merge-request pipelines at the workflow boundary and keeps existing branch and tag pipelines.
- A branch push with an open merge request runs only its branch pipeline.
- GitLab pipelines on `main` and `feature/*` generate a child configuration with `.gitlab/ci/package-pipeline.gitlab-ci.jsonnet`.
- The parent trigger starts branch child pipelines automatically.
- Run the optional manual job for each target whose artifacts you want to retain.
- Tag pipelines resolve one target from metadata before generating the child pipeline.
- The tag child pipeline runs automatically and publishes only after its package job succeeds.
- The parent trigger mirrors child pipeline status.
- Failures in optional branch builds leave the parent status unchanged.
- Failures in automatic tag builds or publication fail the parent.
- The package component uses `golang:alpine` and invokes Task build before GoReleaser packaging.
- The package job installs `curl` so `go tool task download -- <target>` can follow HTTPS redirects.
- Contributor validation and pipeline generation use `golang:alpine` with Go's default `GOTOOLCHAIN=auto` behavior honoring the `go.mod` directive.
- The prepare job exports the rendered child pipeline, and package jobs invoke named Taskfile tasks without a separate toolchain download.
- GitLab branch package builds retain artifacts without publishing Releases.
- Tag publishers copy the archive from the successful package job before GoReleaser cleans its output directory and recomputes the archive checksum.
- GoReleaser uploads the archive and checksum as generic packages and links them from the GitLab Release.
- GitLab contributor validation invokes Go tests, golangci-lint, shell formatting, and Jsonnet checks through `go tool task`.
- The Node, pnpm, and Java contributor checks run in local hooks only.
- The package component installs fuse-overlayfs, runc, RootlessKit, and UID mapping helpers from Alpine packages.
- GitLab declares `APK_CACHE_DIR` in CI variables and caches signed APK files under `.cache/apk/` with a runner-isolated cache key.
- Each job refreshes repository indexes while installing packages, and caches neither indexes nor installed system directories.
- GitHub retains the existing Go module cache and BuildKit GHA layer cache.
  It does not install APK packages on its Ubuntu host or persist APK cache mounts.
- It creates user 1000 and maps `user:100000:65536` in both `/etc/subuid` and `/etc/subgid`.
- It invokes the upstream daemonless script as that user without Docker services.
- The runner must permit unprivileged user namespaces and rootless mounts.
- `feature/*` branches append `-beta` to the package version.
- Both hosts use GoReleaser for these tasks:

  - Build orchestration
  - Release-file selection
  - Packaging
  - Archive checksum generation
  - Tag-triggered publication
- The generated child pipeline includes the local component at `templates/static-release.yml`.
- GitLab component discovery requires the conventional `templates/*.yml` filename, so `templates/static-release.yml` remains the supported exception to the `.yaml` filename rule.
- The parent configuration uses the supported custom configuration path documented by [GitLab](https://docs.gitlab.com/ci/pipelines/settings/#specify-a-custom-cicd-configuration-file), while the local component follows [GitLab's component discovery convention](https://docs.gitlab.com/ci/components/).
- The Task entrypoint queries `go tool task manifest -- get-release-files <target>`.
  Native GoReleaser file filters preserve the root, `bin`, and `sbin` paths.
- Both hosts export the GoReleaser archive and its SHA-256 checksum file.

GitHub publishing uses GoReleaser with `GITHUB_TOKEN`.
GoReleaser creates the release or replaces its existing archive asset.
The configuration uses the tag as the release title and publishes releases with `draft: false` and `prerelease: "false"`.
Reruns apply this configuration to existing releases.
The workflow resolves the target from its tag prefix and uses GoReleaser with `--skip=validate` for target-prefixed tags.
