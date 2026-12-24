# Node Exporter static build

The [glibc](glibc.Dockerfile) and [musl](musl.Dockerfile) builds produce pure-Go binaries for Linux amd64 and arm64.
The release archive contains `bin/node_exporter`, `LICENSE`, and `NOTICE`.

The binary serves Prometheus metrics at `/metrics` on port 9100 by default.
See the [upstream collector documentation](https://github.com/prometheus/node_exporter#collectors) for platform-specific metrics.

```sh
./dist/node-exporter/bin/node_exporter --version
```
