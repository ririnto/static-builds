# Vector Static Build

This target packages the upstream `x86_64-unknown-linux-musl` Vector binary as a static artifact.
Review the [0.59.0 upgrade guide](https://vector.dev/releases/0.59.0/), [0.60.0 upgrade guide](https://vector.dev/releases/0.60.0/), and [0.61.0 upgrade guide](https://vector.dev/highlights/2026-10-29-0-61-0-upgrade-guide/) before upgrading consumer configurations.
Vector 0.60.0 removes `datadog_metrics.series_api_version: v1` and requires an explicit InfluxDB sink `version`.
Vector 0.61.0 defaults scheme-less Vector sink endpoints to HTTPS.
For plaintext destinations, explicitly specify `http://` in `address` or `routing.endpoints`.

## Modules and Features

### Build Options (Explicit)

- `vector/Dockerfile` does not compile from source.
  It unpacks the upstream `x86_64-unknown-linux-musl` release tarball.
- Packaged binary path is `${TARGET_PREFIX}/bin/vector`.
- Because the upstream release binary is reused, source/transform/sink availability is determined by that release.

### Runtime/Packaging Snapshot

- Version/platform metadata is captured in [Runtime Introspection Output](#runtime-introspection-output) with `vector --version`.
- Component inventory is captured with `vector list`.

## Allowed Target-Specific Variations

- This target repackages the upstream musl release tarball instead of compiling Vector from source inside this repository.
- The approved release artifact for this target is `bin/vector`.
- The available sources, transforms, sinks, and enrichment tables are defined by the upstream release selected in `metadata.json`.

## Run the image

The final image in the [Dockerfile](Dockerfile) starts from `scratch` and contains no Vector configuration or operating system CA bundle.
Mount a configuration file at `/etc/vector/vector.yaml`, the image's default configuration path.
To use another path, mount the file at that path inside the container.
Pass `--config` and that path after the image name, for example `--config /etc/vector/custom.yaml`.

For TLS connections that use OpenSSL's default trust store, mount a trusted PEM CA bundle and set `SSL_CERT_FILE` to the bundle's path inside the container.
Use a bundle that contains the CA certificates needed to verify the peer.
Keep certificate verification enabled.
See the [Vector TLS documentation](https://vector.dev/docs/reference/configuration/tls/) for how Vector locates trusted certificates.

For example, run the image tagged `vector-static:local` from a directory containing `vector.yaml` and `ca-bundle.pem`:

```bash
docker run --rm \
  --mount "type=bind,source=$(pwd)/vector.yaml,target=/etc/vector/vector.yaml,readonly" \
  --mount "type=bind,source=$(pwd)/ca-bundle.pem,target=/etc/vector/ca-bundle.pem,readonly" \
  --env SSL_CERT_FILE=/etc/vector/ca-bundle.pem \
  vector-static:local
```

## How to Verify

> [!NOTE]
>
> Outputs are under `dist/vector/`.
> The build caller selects this directory with an explicit `--output` argument.

```bash
./dist/vector/bin/vector list
```

## Runtime Introspection Output

### Historical capture provenance

The output below is a historical snapshot, not verification of the version currently selected in [metadata.json](../metadata.json).
The recorded version output identifies Vector 0.53.0 for `x86_64-unknown-linux-musl`, with reported revision `2b51b40` and timestamp `2026-01-27 21:46:39.386326724`.
That timestamp is part of the binary's version report, not an established capture date.
The [Dockerfile](Dockerfile) unpacks the upstream musl release binary and checks the binary in its Dockerfile verify stage before export.

The following details about the historical capture are unknown:

- Capture date
- Repository revision
- Release tag
- Exact invocation
- Host or container environment
The source-backed commands below capture the same introspection surfaces, but do not establish how the historical output was collected.

### Regenerate the snapshot

From the repository root, use the [GoReleaser configuration](../.goreleaser.yaml) to build and package the target selected by the current metadata, then run the capture commands on a compatible Linux host.
The default build platform is `linux/amd64`.
The build caller invokes Task to download the inputs and run rootless BuildKit, including the Dockerfile verify stage.
These commands assume the GoReleaser artifact directory.
Adjust the paths when invoking the low-level Task build with a different `--output` destination.

```bash
TAG=vector-local go tool task snapshot -- vector
./dist/vector/bin/vector --version
./dist/vector/bin/vector list
```

Record these details with any replacement output:

- Capture date
- Repository revision
- Selected metadata versions
- Build platform
- Build environment
- Exact commands
- Results
Preserve errors and distinguish build results from the host captures above.
A current-metadata build produces a new snapshot and does not reconstruct the unknown historical environment.
The historical output below has been preserved without running these commands for this documentation change.

### vector --version

```text
vector 0.53.0 (x86_64-unknown-linux-musl 2b51b40 2026-01-27 21:46:39.386326724)
```

### vector list

```text
Sources:
- amqp
- apache_metrics
- aws_ecs_metrics
- aws_kinesis_firehose
- aws_s3
- aws_sqs
- datadog_agent
- demo_logs
- dnstap
- docker_logs
- eventstoredb_metrics
- exec
- file
- file_descriptor
- fluent
- gcp_pubsub
- heroku_logs
- host_metrics
- http
- http_client
- http_server
- internal_logs
- internal_metrics
- journald
- kafka
- kubernetes_logs
- logstash
- mongodb_metrics
- mqtt
- nats
- nginx_metrics
- okta
- opentelemetry
- postgresql_metrics
- prometheus_pushgateway
- prometheus_remote_write
- prometheus_scrape
- pulsar
- redis
- socket
- splunk_hec
- static_metrics
- statsd
- stdin
- syslog
- unit_test
- unit_test_stream
- vector
- websocket

Transforms:
- aggregate
- aws_ec2_metadata
- dedupe
- exclusive_route
- filter
- incremental_to_absolute
- log_to_metric
- lua
- metric_to_log
- reduce
- remap
- route
- sample
- tag_cardinality_limit
- throttle
- trace_to_log
- window

Sinks:
- amqp
- appsignal
- aws_cloudwatch_logs
- aws_cloudwatch_metrics
- aws_kinesis_firehose
- aws_kinesis_streams
- aws_s3
- aws_sns
- aws_sqs
- axiom
- azure_blob
- azure_monitor_logs
- blackhole
- clickhouse
- console
- databend
- datadog_events
- datadog_logs
- datadog_metrics
- datadog_traces
- doris
- elasticsearch
- file
- gcp_chronicle_unstructured
- gcp_cloud_storage
- gcp_pubsub
- gcp_stackdriver_logs
- gcp_stackdriver_metrics
- greptimedb
- greptimedb_logs
- greptimedb_metrics
- honeycomb
- http
- humio_logs
- humio_metrics
- influxdb_logs
- influxdb_metrics
- kafka
- keep
- logdna
- loki
- mezmo
- mqtt
- nats
- new_relic
- opentelemetry
- papertrail
- postgres
- prometheus_exporter
- prometheus_remote_write
- pulsar
- redis
- sematext_logs
- sematext_metrics
- socket
- splunk_hec_logs
- splunk_hec_metrics
- statsd
- unit_test
- unit_test_stream
- vector
- webhdfs
- websocket
- websocket_server

Enrichment tables:
- file
- geoip
- memory
- mmdb
```
