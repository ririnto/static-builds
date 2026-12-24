# CoreDNS Static Build

The [glibc](glibc.Dockerfile) and [musl](musl.Dockerfile) builds use the upstream plugin configuration and disable CGO.
`GOTOOLCHAIN=local` prevents the upstream Makefile from selecting and downloading a different Go toolchain.
The archive contains `coredns` at its root.

```sh
./dist/coredns/coredns -version
./dist/coredns/coredns -plugins
```
