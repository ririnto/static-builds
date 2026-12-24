# Monit Static Build

The [glibc](glibc.Dockerfile) and [musl](musl.Dockerfile) builds enable large-file support without PAM.
They relink the upstream archives with static OpenSSL and zlib to produce the required static PIE `bin/monit`.

The image runs Monit in the foreground with `-I`.
Use `-t` to check configuration syntax before starting a service.

```sh
./dist/monit/bin/monit -V
./dist/monit/bin/monit -h
```
