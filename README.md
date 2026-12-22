# static-builds

Build and verify static Linux binaries, then package selected files as a release archive.
Start with a [local container build](#local-container-builds) or use [rootless BuildKit on Linux](#build-configuration).
Choose a [target](#allowed-target-specific-variations) for its runtime requirements and verification commands.

## Features

Use the default build for [release archives](#build-and-package-without-publishing) or build a [glibc variant](#glibc-variants) to check compatibility.
For deployment, compare the image's runtime files with the smaller selection in the archive.

## Prerequisites

- **Compose** requires Docker Compose 2.17 or later and a running Linux Docker daemon.
  The [build container](compose.yaml) supplies Go, curl and rootless BuildKit.
  Use this route on macOS and Windows.
- **Native Linux** requires a non-root account, the Go version in [go.mod](go.mod), `rootlesskit`, `runc`, subordinate UID and GID mappings, and permission to create unprivileged user namespaces.
  Go manages the BuildKit client and daemon.
- **Contributor checks** require the [development tools](.github/CONTRIBUTING.md#contributor-checks).
  You can run them without building a target.

Allow access to upstream source hosts, image registries and the package or language repositories used by the target.
For example, [nginx](nginx/musl.Dockerfile) installs Alpine packages and [CoreDNS](coredns/musl.Dockerfile) may fetch Go modules.
The build stages supply target compilers.

Install `curl` for direct downloads.
The [downloader](cmd/download/main.go) follows HTTPS redirects only.
If `curl` is missing, use `wget` for direct HTTPS URLs with `--max-redirect=0`.
BusyBox `wget` lacks this option.
The fallback also needs GNU Coreutils or BusyBox `timeout`, or GNU Coreutils `gtimeout` on macOS.
For a slow transfer, adjust `DOWNLOAD_MAX_TIME` in decimal seconds per attempt.
The default is 300 seconds and the minimum is `0.001` seconds.

## Usage

Run commands from the repository root and specify a target each time.
Snapshots produce a local archive and checksum without creating a tag or publishing a release.

> [!CAUTION]
>
> Package one target at a time per checkout.
> Copy any archives you need elsewhere before the next run clears `dist/packages/`.
> The exported files under `dist/<target>/` survive this cleanup.

### Local container builds

```sh
mkdir -p .cache dist
docker compose build build
docker compose run --rm build dnsmasq
```

Replace `dnsmasq` with the target's directory name.
Compose builds glibc by default with `TAG=local` and writes `dist/packages/dnsmasq-local.tgz` and its `.sha256` file.
To choose musl, run `SNAPSHOT_TASK=snapshot:musl docker compose run --rm build dnsmasq`.
It writes `dist/packages/dnsmasq-local-musl.tgz` and its checksum.
To name the archive for the [offline verification example](#build-and-package-without-publishing), run `TAG=dnsmasq-local docker compose run --rm build dnsmasq`.

Compose mounts the checkout read-only except for `.cache/` and `dist/`.
Create both directories first and make them writable by the build user.
On native Linux, set `BUILDER_UID=$(id -u)` when building the tooling image if your non-root UID differs from 1000.
Reuse the same UID with existing Go and BuildKit cache volumes.
The container leaves checkout ownership unchanged and disables Go VCS stamping so linked worktrees can build without their external Git directory.

> [!CAUTION]
>
> Run only trusted inputs in the build container.
> The [rootless Docker setup](https://github.com/moby/buildkit/blob/v0.34.2/docs/rootless.md#docker) relaxes seccomp and unmasks system paths.

The builder uses the native snapshotter without a FUSE device and keeps the process sandbox enabled.
It needs no Docker socket, privileged mode, published ports or host networking.
If AppArmor denies the build, ask the host administrator for a compatible rootless profile.
Keep host security controls enabled.

### Build configuration

For a direct build, configure the [native Linux prerequisites](#prerequisites).
Set `XDG_RUNTIME_DIR` to a private, writable runtime directory for your user.
Use a separate directory for each concurrent daemon because they use a fixed socket path.
Set the following commands before invoking [Task](Taskfile.yaml) or pnpm.

```sh
export BUILDCTL="go tool buildctl"
export BUILDKITD="go tool buildkitd"
go tool task
TAG=nginx-local go tool task snapshot -- nginx
```

`go tool task` lists the available commands.
If you installed the [pnpm tools](package.json), `pnpm run tasks` lists the same tasks and `TAG=nginx-local pnpm build nginx` runs the same snapshot steps.
To fetch sources alone, run `go tool task download -- nginx` or `pnpm download nginx`.

The default platform is `linux/amd64`.
`BUILDKIT_PLATFORM` selects the output architecture while the daemon runs on the host architecture.
Use a native worker or configure emulation on the host before cross-building.
Vector supports only amd64.
Its musl build uses a fixed x86_64 archive.

- With Compose, run `BUILDKIT_PLATFORM=linux/arm64 docker compose run --rm build dnsmasq`.
- With pnpm on Linux, run `BUILDKIT_PLATFORM=linux/arm64 TAG=nginx-local pnpm build nginx`.

### Independent targets

Each target owns its downloads, build inputs, mutable caches and exported files.
Even [nginx](nginx/README.md) and [nginx-upstream-healthcheck](nginx-upstream-healthcheck/README.md) build independently.
They share tooling and base images but each supplies its own configuration, account files and scripts.
Use distinct output and cache destinations when overriding the defaults.

### Network and platform behavior

To isolate a failure, run the download, build and packaging steps separately.
For example, inspect the build log and export files without packaging them.

```sh
go tool task download -- dnsmasq
go tool task build -- dnsmasq --output type=local,dest=dist/dnsmasq --progress=plain
```

Supply `--output` for a direct BuildKit export.
Use `build:musl` to export musl without packaging or `snapshot:musl` to build and package musl.
The worker must support that output type, the selected platform and any cache backends you request.
The [build context](.dockerignore) includes completed downloads and excludes locks, partial downloads, private tooling and previous output.

Use `go tool task buildctl -- --help` for client options.
Pass them after the target to `build`, `build:musl`, `snapshot`, `snapshot:musl` or the Compose service.
For example, add `--import-cache type=local,src=.cache/dnsmasq` and `--export-cache type=local,dest=.cache/dnsmasq,mode=max` to reuse a local cache.
Compose also retains internal state in its `buildkit-state` volume.

- Pass `--opt force-network-mode=none` to disable networking for Dockerfile `RUN` steps.
- Host networking requires `--opt force-network-mode=host --allow network.host` and explicit daemon permission for `network.host`.
- Use `BUILDKITD_FLAGS` for host-specific daemon options.
- On a cold Go cache, allow time for tool compilation before the client connects, as in the [CI setup](.github/actions/setup-buildkit/action.yml).

### Build and package without publishing

For a local snapshot on a configured Linux host, run the complete sequence with one command.

```sh
TAG=dnsmasq-local pnpm build dnsmasq
```

Task passes the [manifest](metadata.json) selection to [GoReleaser](.goreleaser.yaml) as `RELEASE_FILES`.
To troubleshoot a missing package member, compare the following output with the regular files under `dist/dnsmasq/`.

```sh
go tool task manifest -- get-release-files dnsmasq
```

To run GoReleaser on existing exports, use `go tool task goreleaser -- <target> <command> [options...]`.
Put global options after the command.
For a local archive, use `release --clean --snapshot --verbose --timeout=6h --skip=publish,validate`.
Changing `--timeout` cannot extend a CI runner or project limit.

The glibc snapshot is `dist/packages/<target>-<tag>.tgz`.
The musl snapshot ends in `-musl.tgz`.
Both variants use the same local package directory, so move the first archive and checksum out before building the other variant in the same checkout.
Its [SHA-256 checksum](https://goreleaser.com/customization/package/checksum/) is a separate `.tgz.sha256` file containing exactly 64 hexadecimal characters without a filename or trailing newline.
Compare the digest with a trusted checksum before using the archive.
It provides no signature or verification of upstream source downloads.

Keep both files together under their original names and use the release's `metadata.json`.
Before going offline, run `GOTOOLCHAIN=local go version` and check the result against [go.mod](go.mod).
`GOTOOLCHAIN=local` prevents Go from switching to a newer downloaded toolchain.
If the version is too old, select a compatible Go installation on `PATH`.
Run `GOTOOLCHAIN=local go tool task manifest -- get-release-files dnsmasq` with that installation to populate its module cache.

```sh
GOPROXY=off GOTOOLCHAIN=local go tool task manifest -- verify-release dnsmasq dist/packages/dnsmasq-dnsmasq-local.tgz
```

If you have the compiled metadata tool, run `metadata verify-release <target> <archive>` beside `metadata.json` without installing Go.
The [verifier](cmd/metadata/release.go) reads the archive without extracting or running it.
It checks the digest and requires exactly one regular file for each `release_files` path.
For a version-only filename, select the target from the release tag and use the manifest from that release.
For a target-prefixed filename, the longest matching target name wins.

Success prints `verified` followed by the path and exits with status zero.
A missing file, bad digest, ambiguous target, duplicate entry or unexpected member produces a diagnostic on standard error and a nonzero exit status.
For `module lookup disabled`, check the active installation's `go env GOMODCACHE` and prepare the dependencies before retrying offline.
If the verifier reports extra data after the tar end marker, use the original archive and its matching checksum.
Repacking can change both the padding and the digest.

### Running HAProxy binary image

Check a local configuration with the HAProxy image.
Replace `haproxy-static:local` with your image name.

```sh
docker run --rm \
  -v "$(pwd)/haproxy.cfg:/etc/haproxy/haproxy.cfg:ro" \
  haproxy-static:local -c -f /etc/haproxy/haproxy.cfg
```

## Project Structure

Use [metadata.json](metadata.json) to find targets and [Taskfile.yaml](Taskfile.yaml) to trace build commands.
The [download command](cmd/download/main.go) caches sources in `.cache/downloads/<target>/`.
The [metadata command](cmd/metadata/main.go) uses the [manifest parser](internal/metadata/parser.go) to resolve versions, tag prefixes and release files.
See the [state machines](.github/state-machines.md) for lock ownership, failure handling and publication boundaries.

## Contributing

Follow the [contribution guide](.github/CONTRIBUTING.md) for documentation style, checks, commits, issues and pull requests.

## glibc variants

Use the target's `glibc.Dockerfile` to check a separate Linux image without changing the default release.
C and C++ builds use Debian's glibc toolchain.
Go targets disable CGO and link no C library.
Vector builds from Rust source for `linux/amd64`.

Download the sources first and choose a separate destination for the glibc output.
The build may still need the network for package managers and language tools.

```sh
go tool task download -- dnsmasq
go tool task build:glibc -- dnsmasq --output type=local,dest=dist/dnsmasq-glibc
```

The verifier rejects ELF files that need a dynamic loader or shared libraries.
For glibc binaries, it also checks the GNU ABI against the kernel baseline in [metadata.json](metadata.json).
Each glibc build runs the executable's version command under `strace` in UBI 10, CentOS 7 and Alpine before copying the files into the final image.
The Alpine stage runs that command without network access or a glibc compatibility package.
These checks exercise startup on the host kernel, not service traffic or external name service modules.
The [glibc build checks](.github/workflows/check-glibc.yml) upload OCI image archives without publishing them.

## Developer Guide

### Dependency Updates

Change versions, source URLs and build or verification images in [metadata.json](metadata.json).
To see what BuildKit and the downloader receive after substitution, run the following commands for your target.

```sh
go tool task manifest -- get-env nginx
go tool task manifest -- get-downloads nginx
```

Prefer supported LTS releases and use supported stable releases when upstream offers no LTS series.
Follow the [HAProxy LTS branches](https://www.haproxy.org/), [Abseil releases](https://abseil.io/about/releases), [nginx stable series](https://nginx.org/en/download.html), [Go support policy](https://go.dev/doc/devel/release#policy) and [Alpine support window](https://alpinelinux.org/releases/).
Select a supported UBI minimal image.
The unqualified `redhat/ubi10-minimal` image resolves through Docker Hub.

Use release tags or, when no suitable tag exists, a maintained upstream branch.
Do not pin dependencies with commit hashes or container image digests.
The downloader reuses nonempty release archives but refreshes branch archives on each call.
If a download times out waiting for a lock after 60 seconds, check for another downloader or transfer process using that destination.
Keep the [lock file](.claude/skills/formal-verification/references/branch-download/source-map.md) in place.

Alpine builds stay on 3.23.x for older container hosts.
Alpine 3.24 uses musl 1.2.6, which routes `pwrite()` through `pwritev2()`.
Older kernels may lack that syscall and older seccomp profiles may block it.
Check this compatibility if nginx [exits while writing its PID file](https://github.com/nginx/docker-nginx/issues/1059).

Check [Dependabot's coverage](.github/dependabot.yaml) before relying on automated updates.
Update manifest versions and image arguments, GitLab dependencies and the Markdown schema reference manually.

### Target Structure

Use the same name for the directory, manifest key and Task argument.
Keep `musl.Dockerfile`, `glibc.Dockerfile` and the target README together.
Only the default profile supplies release packages.

### Adding a New Target

1. Create the target directory and both Dockerfiles.
2. Add one entry to [metadata.json](metadata.json) with a unique tag prefix, version variable, release paths, environment and downloads.
   Start from a similar target for the full set of build and verification images.
   This example shows how the version variable connects the URL and archive name.

   ```json
   {
     "your-target": {
       "tag_prefix": "your-target",
       "version_env_var": "YOUR_TARGET_VERSION",
       "release_files": ["bin/your-target"],
       "env": {
         "YOUR_TARGET_VERSION": "1.0.0"
       },
       "downloads": [
         {
           "url": "https://example.com/your-target-{YOUR_TARGET_VERSION}.tar.gz",
           "name": "your-target-{YOUR_TARGET_VERSION}.tar.gz"
         }
       ]
     }
   }
   ```

3. Compile and verify the target in Dockerfile stages before copying the verified files into `scratch`.
   Read the archive from `.cache/downloads/your-target/` and check executable permissions, static linking and startup before export.
   The final path must match `release_files`.
   For example, if the verify stage contains `/out/bin/your-target`, export the binary as follows.

   ```dockerfile
   FROM scratch
   COPY --from=verify /out/bin/your-target /bin/your-target
   ENTRYPOINT ["/bin/your-target"]
   ```

   See the [Apache Exporter build](apache-exporter/musl.Dockerfile) for a complete example that reads a downloaded archive and verifies the executable.

4. Append `your-target-*` to `on.push.tags` in the [tag workflow](.github/workflows/release-from-tag.yml).
   Keep the other filters, target resolution and reusable workflow call intact.
   GitHub needs a static filter even though the manifest resolves the target.

5. Run `go tool task manifest -- get-target-from-tag your-target-1.0.0-1` and check that it prints `your-target`.
6. Run `TAG=your-target-local pnpm build your-target` and [verify the archive](#build-and-package-without-publishing).
7. Document runtime requirements and approved exceptions in the target's README.

### Best Practices

Use static PIE flags such as `-fPIE -pie` where supported.
Cache Alpine or DNF downloads with `--mount=type=cache`.
Name the version variable `{TARGET}_VERSION` and use it in the archive name and URL so upgrades require a single version edit.

### Allowed Target-Specific Variations

Use each guide to check its builder, packaged files and runtime requirements before applying a change to another target.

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

### musl 없는 정적 빌드 후보

Docker Desktop의 동일한 arm64 Linux 커널에서 정적 바이너리의 ELF와 배포판별 시작을 확인했다.
별도 커널, 별도 하드웨어, 장시간 서비스 실행, 네트워크 질의 및 GitHub 호스티드 러너 실행은 검증 범위 밖이다.

릴리스 빌드의 기본 플랫폼은 `linux/amd64`다.
musl build checks는 amd64와 arm64 네이티브 러너에서 각 아키텍처용 스냅샷을 빌드한다.

- [musl build checks](.github/workflows/check-builds.yml)
- [GitHub 호스티드 러너](https://docs.github.com/en/actions/reference/runners/github-hosted-runners)

2026-10-12 UTC에 `linux/amd64` 정적 대상 아홉 개의 빌드와 패키지 파일 목록을 확인했다.
새로 내보낸 nginx-upstream-healthcheck 바이너리는 독립 실행 스위트를 통과했고 수명 주기 회귀 검사 24건도 통과했다.
당시 대상 버전, 명령, 범위는 원래 검증 기록에 있다. [이슈 #47](https://github.com/ririnto/static-builds/issues/47) · [PR #50 검증 기록](https://github.com/ririnto/static-builds/pull/50)

C 라이브러리별 빌드를 추가하는 대상은 해당 대상 디렉터리에 `musl.Dockerfile`과 `glibc.Dockerfile`을 둔다.
빌드 명령, 워크플로 및 참조 경로에는 사용하는 Dockerfile 이름을 명시한다.
배포판 버전별 검증은 같은 멀티스테이지 빌드에 배포판당 한 스테이지로 둔다.
기존 기본 빌드의 이미지 태그는 그대로 유지하며, 이미지 참조는 `metadata.json`에서 관리한다.

Apache Exporter는 [`musl.Dockerfile`](apache-exporter/musl.Dockerfile)에서 `CGO_ENABLED=0`으로 빌드한다.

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

당시 arm64 실험은 다음 이미지 태그를 사용했다.
현재 dnsmasq glibc 빌드 명령은 [대상 문서](dnsmasq/README.md#glibc-static-pie-candidate)에 있다.

- `mirror.gcr.io/library/golang:1-alpine`
- `mirror.gcr.io/library/alpine:3.23.8`
- `debian:11.11-slim`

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
docker run --rm --name static-builds-271-go-build --pull=missing --platform linux/arm64 --mount "type=bind,source=$PWD/.cache/issue-271,target=/evidence" mirror.gcr.io/library/golang:1-alpine sh -ec '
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

#### Debian 11 glibc sysroot 실험 기록

이전 호환성 기준에 맞춰 Debian 11에서 sysroot를 추출한다. [Debian 릴리스 목록](https://www.debian.org/releases/)
기본 `apt-get download libc6-dev linux-libc-dev libgcc-10-dev`는 보안 저장소의 패키지 두 개에서 HTTP 404를 받아 `100`으로 종료했다.
아래 명령은 `bullseye`의 패키지 버전을 지정해 `0`으로 종료했다.
APT는 `_apt`의 다운로드 디렉터리 접근 경고도 기록했다.

```sh
docker run --rm --name static-builds-271-debian-sysroot --pull=missing --platform linux/arm64 --mount "type=bind,source=$PWD/.cache/issue-271,target=/evidence" debian:11.11-slim sh -ec '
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

#### dnsmasq 2.93의 GCC와 glibc 실험 기록

```sh
docker run --rm --name static-builds-271-gcc-build --pull=missing --platform linux/arm64 --mount "type=bind,source=$PWD/.cache/issue-271,target=/evidence" mirror.gcr.io/library/alpine:3.23.8 sh -ec '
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
docker run --rm --name static-builds-271-zig-build --pull=missing --platform linux/arm64 --mount "type=bind,source=$PWD/.cache/issue-271,target=/evidence" mirror.gcr.io/library/alpine:3.23.8 sh -ec '
  apk add --no-cache ca-certificates curl make pkgconf xz linux-headers
  mkdir -p /build/zig
  curl -fLsS --max-time 120 https://ziglang.org/download/0.17.1/zig-aarch64-linux-0.17.1.tar.xz -o /build/zig.tar.xz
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
docker run --rm --name static-builds-271-cosmo-build --pull=missing --platform linux/arm64 --mount "type=bind,source=$PWD/.cache/issue-271,target=/evidence" mirror.gcr.io/library/alpine:3.23.8 sh -ec '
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
docker run --rm --name static-builds-271-rust-build --pull=missing --platform linux/arm64 --mount "type=bind,source=$PWD/.cache/issue-271,target=/evidence,readonly" mirror.gcr.io/library/alpine:3.23.8 sh -ec '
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
배포판 스테이지는 Docker Hub의 다음 태그를 arm64에서 사용했다.
원본 pull이 익명 한도로 거절되면 Alpine과 CentOS는 `mirror.gcr.io/library`, Debian은 `public.ecr.aws/docker/library`의 같은 태그를 사용할 수 있다.
UBI 9는 Red Hat의 `registry.access.redhat.com/ubi9/ubi-minimal`에서도 받을 수 있다.
원래 조사의 Amazon Linux 범위와 Alpine 릴리스 계열은 각 배포판의 공식 문서를 참고한다. [Amazon Linux 컨테이너](https://docs.aws.amazon.com/linux/al2023/ug/base-container.html) · [Alpine 릴리스 목록](https://alpinelinux.org/releases/) · [원래 조사](https://github.com/ririnto/static-builds/issues/271)

| 이미지 태그 | Go 종료 | GCC/glibc 종료 | Zig | Cosmopolitan | Rust |
| --- | --- | --- | --- | --- | --- |
| `centos:7.9.2009` | `0` | `0` | 미실행 | 미실행 | 미실행 |
| `redhat/ubi9-minimal:9.9-1796072640` | `0` | `0` | 미실행 | 미실행 | 미실행 |
| `debian:9.13-slim` | `0` | `0` | 미실행 | 미실행 | 미실행 |
| `debian:11.11-slim` | `0` | `0` | 미실행 | 미실행 | 미실행 |
| `debian:13.8-slim` | `0` | `0` | 미실행 | 미실행 | 미실행 |
| `alpine:3.23.8` | `0` | `0` | 미실행 | 미실행 | 미실행 |
| `alpine:3.24.4` | `0` | `0` | 미실행 | 미실행 | 미실행 |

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

FROM centos:7.9.2009 AS centos7
COPY apache-exporter dnsmasq-glibc /usr/local/bin/
COPY --from=probe /probe /probe
RUN --network=none /bin/sh /probe centos7

FROM redhat/ubi9-minimal:9.9-1796072640 AS ubi9
COPY apache-exporter dnsmasq-glibc /usr/local/bin/
COPY --from=probe /probe /probe
RUN --network=none /bin/sh /probe ubi9

FROM debian:9.13-slim AS debian9
COPY apache-exporter dnsmasq-glibc /usr/local/bin/
COPY --from=probe /probe /probe
RUN --network=none /bin/sh /probe debian9

FROM debian:11.11-slim AS debian11
COPY apache-exporter dnsmasq-glibc /usr/local/bin/
COPY --from=probe /probe /probe
RUN --network=none /bin/sh /probe debian11

FROM debian:13.8-slim AS debian13
COPY apache-exporter dnsmasq-glibc /usr/local/bin/
COPY --from=probe /probe /probe
RUN --network=none /bin/sh /probe debian13

FROM alpine:3.23.8 AS alpine323
COPY apache-exporter dnsmasq-glibc /usr/local/bin/
COPY --from=probe /probe /probe
RUN --network=none /bin/sh /probe alpine323

FROM alpine:3.24.4 AS alpine324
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
docker run --rm --name static-builds-271-go-elf-control --pull=missing --platform linux/arm64 --mount "type=bind,source=$PWD/.cache/issue-271/apache-exporter,target=/artifact,readonly" mirror.gcr.io/library/golang:1-alpine sh -ec '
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
docker run --rm --name static-builds-271-glibc-nss --pull=missing --platform linux/arm64 --network none --mount "type=bind,source=$PWD/.cache/issue-271/dnsmasq-glibc,target=/artifact,readonly" --entrypoint /bin/sh alpine:3.24.4 -ec '
  mkdir -p /proof/etc /proof/dev
  cp /artifact /proof/dnsmasq
  cp /etc/passwd /etc/group /proof/etc/
  touch /proof/dev/urandom
  test -c /dev/urandom
  chroot /proof /dnsmasq --test --conf-file=/dev/null --server=localhost
'

docker run --rm --name static-builds-271-glibc-nss-recheck --pull=missing --platform linux/arm64 --network none --mount "type=bind,source=$PWD/.cache/issue-271/dnsmasq-glibc,target=/artifact,readonly" --entrypoint /bin/sh alpine:3.24.4 -ec '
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

Run `pnpm check` from the repository root after setting up [contributor checks](.github/CONTRIBUTING.md#contributor-checks).
Dockerfile verification checks linking with `readelf`, startup with `strace` and the relevant module, plugin or feature listings.
Neither check establishes runtime acceptance of the custom healthcheck module.

### Formal verification

The [branch download model](.claude/skills/formal-verification/references/branch-download/README.md) explains how a transport can retain an archive lock after its parent exits.
Run `pnpm render:statecharts` to refresh the SVG after a Mermaid change.

![BranchLock statechart](.claude/skills/formal-verification/references/branch-download/statechart.svg)

## Release Process

### Release Tag Format

GitHub uses `<prefix>-<version>` for automatic releases.
Use `<prefix>-<version>-<suffix>` when tagging an explicit packaging revision.
Read the prefix and version from the target's manifest entry before tagging.

```sh
prefix=$(go tool task manifest -- get-tag-prefix nginx) &&
  version=$(go tool task manifest -- get-official-version nginx) &&
  go tool task manifest -- get-target-from-tag "$prefix-$version-0.2.7-1"
```

The last command checks the proposed tag without creating it.
Use the exact version named by `version_env_var` and a nonempty suffix for a packaging revision.
The suffix can contain dots and dashes.
For example, the command above uses the suffix `0.2.7-1`.
The longest matching prefix wins, so `nginx-upstream-healthcheck-<version>-0.2.7-1` selects the healthcheck target when `<version>` matches its manifest entry.

If you also need a GHCR image, keep the full tag within 128 ASCII characters.
Start with a letter, digit or underscore and use only letters, digits, underscores, periods or dashes.
A valid binary release tag outside those limits skips image publication.

### Automatic GitHub Releases

[Release From Main](.github/workflows/release-from-main.yml) checks the merged manifest on each push to `main`.
It selects targets without a remote tag for their upstream version and builds them in parallel.
Tags under older packaging revisions count for the same upstream version.
An existing tag also excludes a version when its release or assets are incomplete.
This includes matching tags with a slash, although the tag-push workflow does not run for them.
If GitHub cannot supply the tags, the workflow fails before publication.

The workflow queues jobs by target and version, then checks again before building and before publishing.
The publisher claims the canonical tag at the build commit before uploading assets.
A concurrent claim of that tag prevents a second automatic publication.
An external actor can still change tags during publication.
If publication creates the tag but fails to upload assets, inspect the release before recovering it.
Check both the release and image before recovering a partial publication.
Run `gh workflow run release-from-tag.yml --ref <tag>` to rebuild and publish from an existing tag whose commit contains the dispatch workflow.

### Creating a Release from a Tag

Push a new version tag or packaging revision tag to build and publish a release on GitHub or GitLab.
On GitHub, deleting a tag alone does not start a release build.
Pushing the same tag again from a commit with the release workflow rebuilds both libc variants and replaces the corresponding release assets.
Use a new packaging revision tag when existing download bytes must remain unchanged.
Select the destination host and check publication permissions before tagging.
For a [GitLab release](#gitlab-ci), confirm a compatible runner is available.

### Steps to Release

1. Update the target version in [metadata.json](metadata.json), for example `YOUR_TARGET_VERSION` to `2.0.0`.
2. Run a [nonpublishing snapshot](#build-and-package-without-publishing) for each affected target.
   Inspect exported binaries, archive members and the checksum before tagging.

   ```sh
   TAG=your-target-local pnpm build your-target
   ```

3. Commit the version change with a title and body and follow the [pull request procedure](.github/CONTRIBUTING.md#commits-and-pull-requests).

   ```sh
   git add metadata.json
   git commit
   ```

4. Check out the approved release commit and verify the [tag mapping](#release-tag-format).
5. Push the tag only to hosts where you intend to publish.
   GitHub and GitLab do not replicate tags or releases between hosts.

   ```sh
   git tag your-target-2.0.0-1
   git push origin your-target-2.0.0-1
   ```

> [!WARNING]
>
> A release tag starts publication.
> Use a snapshot for a dry run because GitLab has no draft-release mode.

## How It Works

Task downloads sources and runs rootless BuildKit before GoReleaser packages the exported files.
Use `go tool task manifest -- get-release-files <target>` to see the expected archive contents.
For example, [Node Exporter](node-exporter/README.md) includes its license and notice.
The nginx archives contain only the binary.
See the [nginx](nginx/README.md) and [healthcheck](nginx-upstream-healthcheck/README.md) guides for the configuration supplied by their images.

On GitHub and GitLab, separate build and publication jobs handle the packages.
The publication jobs verify the archives before uploading them.
Both paths keep the built archives outside `dist/packages/` during publication.
Both paths pass the glibc archive as `RELEASE_ARCHIVE` and the musl archive as `RELEASE_MUSL_ARCHIVE`.
The publisher uses `--skip=archive,validate` to recalculate the checksum and [publish the existing package](https://goreleaser.com/customization/publish/scm/) without rebuilding.
GitHub names new glibc release assets `<upstream-version>.tgz` and `<upstream-version>.tgz.sha256`.
The corresponding musl assets end in `-musl.tgz` and `-musl.tgz.sha256`.
Older releases may contain only musl in an unqualified archive.
This naming change does not rebuild existing releases.
The release tag identifies the target and any packaging revision.
Select one provider per invocation.
Before retrying, check the existing release because [GoReleaser](.goreleaser.yaml) can replace its assets.

## CI Behavior

For pull requests, the [musl](.github/workflows/check-builds.yml) and [glibc](.github/workflows/check-glibc.yml) build checks compare the tested merge commit with its base parent and build affected targets on native amd64 and arm64 runners.
An individual Dockerfile selects its libc variant.
Changes to other target inputs or to its manifest entry select both.
Shared build inputs select all current targets that use them.
An empty selection skips the build jobs.
Run the glibc build checks manually to build all targets on the selected ref.
Vector runs on amd64 only.
Each job uses a separate checkout and a target and architecture cache.
Musl jobs upload suffixed snapshot packages.
Glibc jobs upload OCI images and unqualified snapshot packages.

On a matching [tag push](.github/workflows/release-from-tag.yml), the [release workflow](.github/workflows/template-release.yml) builds both libc variants with separate caches, scans their exported files with Trivy and uploads both packages with their checksums.
A publisher uses `GITHUB_TOKEN` to create or update the GitHub release.
For an eligible tag, a separate image publication job signs in to GHCR with `--password-stdin` and uses Crane to publish the Linux amd64 glibc image as `ghcr.io/ririnto/static-builds/<target>:<tag>`.
Crane pushes the built image archive without requiring a Docker daemon.
If only one publication fails, check both destinations before choosing a recovery.
The automatic main workflow skips a version once its tag exists.
An explicit tag-triggered run can be rerun to recover a missing image.

## Logging Strategy

Packaging uses verbose logs for troubleshooting, while publication runs without verbose Git output.
Redact credentials in remote URLs before saving or sharing build logs.
For application logs, the [Apache HTTPd package](apache-httpd/README.md) includes `rotatelogs` for piped logging.

## GitLab CI

Set the project's [custom CI/CD configuration path](https://docs.gitlab.com/ci/pipelines/settings/#specify-a-custom-cicd-configuration-file) to [.gitlab-ci.yaml](.gitlab-ci.yaml).
Keep [templates/static-release.yml](templates/static-release.yml) under its current name for [component discovery](https://docs.gitlab.com/ci/components/).
The parent builds the component reference from `CI_COMMIT_REF_NAME` before the [generator](.gitlab/ci/package-pipeline.gitlab-ci.jsonnet) renders the child pipeline.
Set `GITLAB_PACKAGE_RUNNER_TAG` to route build jobs to a compatible runner when needed.

- **Branch builds** start a child pipeline after `go tool task check:go` passes.
  A branch push offers manual jobs only for affected targets.
  If the previous commit cannot be recovered, it offers all targets as manual jobs.
  Changes to either libc Dockerfile select that target because its job packages both variants.
  A manual pipeline still offers every target.
  Branch packages stay in CI and carry `-beta` on every branch except `main`.
  Optional build failures leave the parent status unchanged.
- **Open merge requests** receive only the branch pipeline for each push because the workflow excludes separate merge request pipelines.
- **Tags** select a build job for both libc variants and a publication job that verifies their archives and publishes with GoReleaser.
  Publication requires the remote tag to still point to the build commit.
  The trigger mirrors child status, so a failed tag build or publication fails the parent pipeline.

Check CI capacity and [rootless runner permissions](.github/CONTRIBUTING.md#target-builds-and-packaging) if a job cannot start.
The triggering user needs release access and any required protected-tag permissions.
Enable package uploads for the project.
The publisher uses the existing [GitLab job token](https://goreleaser.com/customization/publish/scm/gitlab/) to upload both archives and their checksums to the Generic Package Registry and link them from the release.
For a self-managed instance, check the checkout's origin, `CI_API_V4_URL` and `CI_SERVER_URL` before changing credentials.
