# nginx

This target builds static nginx with njs and VTS for glibc and musl.
Both nginx targets independently build the same njs scripting profile.
The selected nginx release belongs to the Open Source Stable series.
NGINX Open Source does not publish a separate LTS line.

## Modules and Features

The [Dockerfile](musl.Dockerfile) selects HTTP SSL, HTTP/2, HTTP/3, stream SSL, status, gzip static, stream real IP, and stream SSL preread modules.
It includes VTS and the njs HTTP and stream modules.
FastCGI, uWSGI, SCGI, and memcached modules are disabled.
The [glibc build](glibc.Dockerfile) also supports `auth_request` for access checks, `split_clients` for traffic allocation, `gunzip` for response decompression and `slice` for range caching.

## Allowed Target-Specific Variations

- This target packages only `sbin/nginx`.
- For active upstream probes, use the [healthcheck target](../nginx-upstream-healthcheck/README.md).

## Runtime configuration

The image installs the upstream default configuration at `/config/nginx.conf`.
Mount your configuration at that path.
The image includes minimal `nobody` account records for worker processes and runs nginx in the foreground.
Release archives contain only the binary, so supply your own `config/nginx.conf`, writable logs, and runtime directories when deploying an archive.

## Scripting Installation

The njs HTTP and stream modules use nginx's standard static `--add-module` installation.
Set `js_engine qjs` to select the statically linked QuickJS-NG engine.
The [official engine guidance](https://nginx.org/en/docs/njs/engine.html) recommends QuickJS for new configurations.
This target excludes the optional libxslt dependency.

The njs 1.0.2 release fixes XML security issues CVE-2026-101025 and CVE-2026-101019 and hardens Fetch response handling.
It also changes XML node-mutation compatibility and Fetch response validation.
Review the [official njs 1.0.2 release notes](https://nginx.org/en/docs/njs/changes.html#njs1.0.2) before upgrading existing scripts that use XML or Fetch.

The Dockerfile checks executable permissions, static linking and startup before export.
Run your scripts against the built binary to check application behavior.

## How to Verify

> [!NOTE]
>
> Outputs are under `dist/nginx/`.
> The build caller selects this directory with an explicit `--output` argument.

```bash
./dist/nginx/sbin/nginx -V
```

## Runtime Introspection Output

### Historical capture provenance

The output below is a historical snapshot, not verification of the version currently selected in [metadata.json](../metadata.json).
The recorded output identifies nginx 1.30.0 with nginx-module-vts 0.2.5 and the displayed static PIE configure flags.
The [Dockerfile](musl.Dockerfile) builds from source and checks the built artifact in its Dockerfile verify stage before export.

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
TAG=nginx-local go tool task snapshot -- nginx
./dist/nginx/sbin/nginx -V 2>&1
```

```text
nginx version: nginx/1.30.0
configure arguments:
  --prefix=/home/nobody --with-threads --with-file-aio
  --with-http_ssl_module --with-http_v2_module --with-http_v3_module
  --with-http_realip_module --with-http_gzip_static_module
  --with-http_stub_status_module --without-http_ssi_module
  --without-http_userid_module --without-http_autoindex_module
  --without-http_split_clients_module --without-http_fastcgi_module
  --without-http_uwsgi_module --without-http_scgi_module
  --without-http_memcached_module --without-http_empty_gif_module
  --without-http_browser_module --with-stream --with-stream_ssl_module
  --with-stream_realip_module --with-stream_ssl_preread_module
  --add-module=nginx-module-vts-0.2.5
  --with-cc-opt='-O2 -pipe -fPIE -fstack-protector-strong -fstack-clash-protection
    -ffunction-sections -fdata-sections -fno-delete-null-pointer-checks
    -fno-strict-overflow -fno-strict-aliasing -ftrivial-auto-var-init=zero
    -Wformat -Wformat=2 -Werror=format-security'
  --with-ld-opt='-static -static-pie -static-libgcc -Wl,-E -rdynamic
    -Wl,-z,relro -Wl,-z,now -Wl,-z,noexecstack -Wl,-z,separate-code
    -Wl,--as-needed' --with-libatomic
```
