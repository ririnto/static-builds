# HAProxy Static Build

The [glibc](glibc.Dockerfile) and [musl](musl.Dockerfile) builds include TLS, QUIC, PCRE2 JIT, Lua, Prometheus and OpenTelemetry.
The Linux profile includes epoll, transparent proxying, splice, shared memory, TCP Fast Open, and CPU affinity.
Both profiles enable threads in HAProxy (`USE_THREAD=1`) and the OpenTelemetry C wrapper (`ENABLE_THREADS=ON`).
Both use native pthread locks.
The musl arm64 build uses static PIE.
The musl amd64 build uses `-no-pie -static` because the threaded static PIE crashes during `haproxy -vv`.
This keeps the executable's load address fixed on musl amd64.
The glibc build uses `closefrom()` to close file descriptors.

The external HAProxy OpenTelemetry addon provides OpenTelemetry support, so `haproxy -vv` reports `-OT` but lists the `[OTEL] opentelemetry` filter.
The release archive contains only `sbin/haproxy`.

## OTLP over HTTP

This build supports OTLP over HTTP, not OTLP over gRPC.
Replace `otlp_grpc` exporters with `otlp_http` in the OpenTelemetry YAML configuration referenced by the HAProxy filter.
Local-file and other HTTP-based exporters remain available.

> [!IMPORTANT]
>
> Enable the OTLP/HTTP receiver on the collector.

For trace export, set the endpoint to the collector's `/v1/traces` URL, normally on port 4318 rather than the gRPC port 4317.
For example:

```yaml
exporters:
  traces_http:
    type: otlp_http
    endpoint: "http://localhost:4318/v1/traces"
```

Reference `traces_http` from `signals.traces.<name>.exporters` in the same YAML file.
The [upstream configuration guide](https://github.com/haproxytech/haproxy-opentelemetry/blob/v2.3.0/README.md#configuration) describes the filter, scopes, processors, and providers required for a complete configuration.
Replace `localhost` with the collector's reachable hostname when it runs outside the HAProxy container.
Metrics and logs use `/v1/metrics` and `/v1/logs` respectively when configured.
This build-profile change does not change HAProxy's HTTP/2 proxying of application gRPC traffic.

```sh
./dist/haproxy/sbin/haproxy -vv
```
