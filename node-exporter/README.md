# Node Exporter static build

This target builds Prometheus Node Exporter for Linux amd64 and arm64.
The upstream [Makefile](https://github.com/prometheus/node_exporter/blob/master/Makefile) uses Promu for Linux builds.
The [Dockerfile](musl.Dockerfile) uses the same Go package, disables CGO, and sets the upstream version field from [metadata.json](../metadata.json).
See the upstream [Promu configuration](https://github.com/prometheus/node_exporter/blob/master/.promu.yml) for the binary name, linker flags, and platform scope.

The release archive contains `bin/node_exporter`, `LICENSE`, and `NOTICE`.
GitHub uses `node-exporter-<version>` for automatic releases and appends a suffix for an explicit packaging revision.
New GitHub release assets use the [upstream version as the filename stem](../README.md#how-it-works).
The binary serves Prometheus metrics at `/metrics` on HTTP port `9100` by default.
See the upstream [collector documentation](https://github.com/prometheus/node_exporter#collectors) for platform-specific metric availability.

On macOS and Windows, follow the [local Compose build instructions](../README.md#local-container-builds) with `node-exporter` as the target.
The exported binary is a Linux executable.
Run the `--version` command in a Linux environment that can execute the architecture selected by `BUILDKIT_PLATFORM`.

On a [configured native Linux host](../README.md#prerequisites), use a non-root account to build a nonpublishing snapshot.
Run the exported binary to check its version.

```sh
TAG=node-exporter-local go tool task snapshot -- node-exporter
./dist/node-exporter/bin/node_exporter --version
```
