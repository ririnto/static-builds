# nginx

This target builds static nginx with njs and VTS for glibc and musl.

## Modules and Features

The [Dockerfile](musl.Dockerfile) selects HTTP SSL, HTTP/2, HTTP/3, stream SSL, status, gzip static, stream real IP, and stream SSL preread modules.
It includes VTS and the njs HTTP and stream modules.
FastCGI, uWSGI, SCGI, and memcached modules are disabled.
The [glibc build](glibc.Dockerfile) also supports `auth_request` for access checks, `split_clients` for traffic allocation, `gunzip` for response decompression and `slice` for range caching.

## Package

- This target packages only `sbin/nginx`.
- For active upstream probes, use the [healthcheck target](../nginx-upstream-healthcheck/README.md).

## Runtime configuration

The image installs the upstream default configuration at `/config/nginx.conf`.
Mount your configuration at that path.
The image includes minimal `nobody` account records for worker processes and runs nginx in the foreground.
Release archives contain only the binary, so supply your own `config/nginx.conf`, writable logs, and runtime directories when deploying an archive.

## Scripting Installation

Set `js_engine qjs` to select the statically linked QuickJS-NG engine.
The [official engine guidance](https://nginx.org/en/docs/njs/engine.html) recommends QuickJS for new configurations.
This target excludes the optional libxslt dependency.

The njs 1.0.2 release fixes XML security issues CVE-2026-101025 and CVE-2026-101019 and hardens Fetch response handling.
It also changes XML node-mutation compatibility and Fetch response validation.
Review the [official njs 1.0.2 release notes](https://nginx.org/en/docs/njs/changes.html#njs1.0.2) before upgrading existing scripts that use XML or Fetch.

```bash
./dist/nginx/sbin/nginx -V
```
