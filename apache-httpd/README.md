# Apache HTTPd Static Build

## Build Options (Explicit)

The [musl](musl.Dockerfile) and [glibc](glibc.Dockerfile) builds use static PIE and include `--enable-static-rotatelogs`.
The glibc build adds `mod_logio`, `mod_expires`, and `mod_ratelimit`.

The archive contains `bin/httpd` and `bin/rotatelogs` for piped logging.
Release tags use the `httpd-` prefix.

## Check the binary

```sh
./dist/apache-httpd/bin/httpd -V
./dist/apache-httpd/bin/httpd -l
./dist/apache-httpd/bin/httpd -d "$PWD/dist/apache-httpd" -M
```

Use `httpd -l` for the compiled-module inventory.
The configured-module list from `httpd -M` can report an FQDN warning.
`rotatelogs` has no version-output option, so the Dockerfiles check its ELF artifact without running log rotation.
