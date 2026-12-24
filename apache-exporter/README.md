# Apache Exporter Static Build

The [glibc](glibc.Dockerfile) and [musl](musl.Dockerfile) builds produce a pure-Go binary without a libc dependency.
The release archive contains `bin/apache-exporter`.
The image exposes port 9117.

Check the version of the exported binary on Linux:

```sh
./dist/apache-exporter/bin/apache-exporter --version
```
