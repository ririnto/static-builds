# Vector Static Build

The [musl Dockerfile](musl.Dockerfile) packages the upstream x86_64 release binary.
The [glibc build](glibc.Dockerfile) builds from Rust source.
The archive contains `bin/vector`.

Review the [upstream release notes](https://vector.dev/releases/) when upgrading configuration.
Vector 0.60.0 removes `datadog_metrics.series_api_version: v1` and requires an explicit InfluxDB sink `version`.
Vector 0.61.0 defaults scheme-less Vector sink endpoints to HTTPS.

> [!IMPORTANT]
>
> For plaintext destinations, specify `http://` in `address` or `routing.endpoints`.

## Run the image

The final image in the [Dockerfile](musl.Dockerfile) starts from `scratch` and contains no Vector configuration or operating system CA bundle.
Mount a configuration file at `/etc/vector/vector.yaml`, the image's default configuration path.
Pass `--config` to use a different mounted configuration.

For TLS connections that use OpenSSL's default trust store, mount a trusted PEM CA bundle and set `SSL_CERT_FILE` to the bundle's path inside the container.
Use a bundle that contains the CA certificates needed to check the peer certificate.
Keep certificate checks enabled.
See the [Vector TLS documentation](https://vector.dev/docs/reference/configuration/tls/) for how Vector locates trusted certificates.

For example, run the image tagged `vector-static:local` from a directory containing `vector.yaml` and `ca-bundle.pem`:

```bash
docker run --rm \
  --mount "type=bind,source=$(pwd)/vector.yaml,target=/etc/vector/vector.yaml,readonly" \
  --mount "type=bind,source=$(pwd)/ca-bundle.pem,target=/etc/vector/ca-bundle.pem,readonly" \
  --env SSL_CERT_FILE=/etc/vector/ca-bundle.pem \
  vector-static:local
```

```sh
./dist/vector/bin/vector --version
./dist/vector/bin/vector list
```
