# Apache Exporter Static Build

This target builds the upstream Apache Exporter source into a statically linked Go binary.

## Build Options (Explicit)

The [Dockerfile](musl.Dockerfile) defines the Go build and version linker flags.

## Allowed Target-Specific Variations

- The pure-Go binary needs no C runtime.
- The release archive contains `bin/apache-exporter`.
- The container exposes port `9117` and starts `./bin/apache-exporter`.

## How to Verify

> [!NOTE]
>
> Outputs are under `dist/apache-exporter/`.
> The build caller selects this directory with an explicit `--output` argument.

On macOS and Windows, follow the [local Compose build instructions](../README.md#local-container-builds) with `apache-exporter` as the target.
The exported binary is a Linux executable.
Run the `--version` command in a Linux environment that can execute the architecture selected by `BUILDKIT_PLATFORM`.

On a [configured native Linux host](../README.md#prerequisites), build a nonpublishing snapshot as a non-root user and check the version.

```bash
set -eo pipefail
TAG=apache-exporter-local go tool task snapshot -- apache-exporter
version=$(go tool task manifest -- get-official-version apache-exporter)
./dist/apache-exporter/bin/apache-exporter --version 2>&1 | grep -F -- "$version"
```
