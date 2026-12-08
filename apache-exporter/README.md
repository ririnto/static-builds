# Apache Exporter Static Build

This target builds the upstream Apache Exporter source into a statically linked Go binary.

## Build Options (Explicit)

- `musl.Dockerfile` uses a Go builder image based on Alpine and compiles with `CGO_ENABLED=0`, `GOOS=linux`, and the BuildKit `TARGETARCH`.
- The build writes `${TARGET_PREFIX}/bin/apache-exporter` and defaults `TARGET_PREFIX` to `/out`.
- The build injects `APACHE_EXPORTER_VERSION` into the upstream version variable with Go linker flags.

## Allowed Target-Specific Variations

- This target uses a Go/Alpine builder and a pure-Go build path instead of the Alpine C toolchain pattern used by other targets.
- The release archive contains `bin/apache-exporter`.
- The container exposes port `9117` and starts `./bin/apache-exporter`.
- Run `--version` to inspect the binary after a build.

## How to Verify

> [!NOTE]
>
> Outputs are under `dist/apache-exporter/`.
> The build caller selects this directory with an explicit `--output` argument.

On macOS and Windows, follow the [local Compose build instructions](../README.md#local-container-builds) with `apache-exporter` as the target.
The exported binary is a Linux executable.
Run the `--version` command in a Linux environment that can execute the architecture selected by `BUILDKIT_PLATFORM`.
The PR and tag release workflows use `runtime.Dockerfile` to run the exported default binary offline across the [runtime matrix](../.github/actions/verify-runtime-matrix/action.yml) before packaging it.

On a [configured native Linux host](../README.md#prerequisites), build a nonpublishing snapshot as a non-root user and check the version.

```bash
TAG=apache-exporter-local go tool task snapshot -- apache-exporter
./dist/apache-exporter/bin/apache-exporter --version 2>&1 | grep -F '1.1.3'
```
