# CoreDNS Static Build

This target builds a static CoreDNS binary from source using Go.

## Modules and Features

### Build Options (Explicit)

- The [Dockerfile](musl.Dockerfile) defines the build command and options.
- `GOTOOLCHAIN=local` uses the compiler installed by the Go builder image selected in `metadata.json`.
- The local toolchain setting overrides the upstream Makefile's older compiler selection and prevents an automatic toolchain download.
- `CGO_ENABLED=0` forces a pure-Go build without libc runtime dependencies.
- The build uses the upstream plugin configuration.

### Runtime/Packaging Snapshot

- `coredns -plugins` lists the plugins shown in [Runtime Introspection Output](#runtime-introspection-output).
- `coredns -version` reports the binary version and platform.

## Allowed Target-Specific Variations

- This target uses a Go builder image and a pure-Go build path instead of the Alpine C toolchain pattern used by many other targets.
- The packaged artifact is emitted as `coredns` instead of a `bin/` or `sbin/` path.
- The verify stage reports the plugin inventory and binary version.

## How to Verify

> [!NOTE]
>
> Outputs are under `dist/coredns/`.
> The build caller selects this directory with an explicit `--output` argument.

```bash
./dist/coredns/coredns -plugins
```

## Runtime Introspection Output

### Historical capture provenance

The output below is a historical snapshot, not verification of the version currently selected in [metadata.json](../metadata.json).
The recorded version output identifies CoreDNS 1.14.1 on `linux/amd64` with Go 1.26.0.
The [Dockerfile](musl.Dockerfile) builds with `CGO_ENABLED=0` and `BUILDOPTS="-v -trimpath"` and checks the built artifact in its Dockerfile verify stage before export.

The following details about the historical capture are unknown:

- Capture date
- Repository revision
- Release tag
- Exact invocation
- Host or container environment

The source-backed commands below capture the same introspection surfaces, but do not establish how the historical output was collected.

### Regenerate the snapshot

Follow the [runtime capture procedure](../.github/CONTRIBUTING.md#capturing-runtime-output) on a compatible Linux host.
Run these commands from the repository root with the current metadata.

```bash
TAG=coredns-local go tool task snapshot -- coredns
./dist/coredns/coredns -version
./dist/coredns/coredns -plugins
```

### coredns -version

```text
CoreDNS-1.14.1
linux/amd64, go1.26.0, 
```

### coredns -plugins

```text
acl
any
auto
autopath
azure
bind
bufsize
cache
cancel
chaos
clouddns
debug
dns64
dnssec
dnstap
erratic
errors
etcd
file
forward
geoip
grpc
grpc_server
header
health
hosts
https
https3
k8s_external
kubernetes
loadbalance
local
log
loop
metadata
minimal
multisocket
nomad
nsid
pprof
prometheus
quic
ready
reload
rewrite
root
route53
secondary
sign
template
timeouts
tls
trace
transfer
tsig
view
whoami
on
```
