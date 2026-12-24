# dnsmasq Static Build

The [musl Dockerfile](musl.Dockerfile) keeps the upstream feature defaults.
The [glibc build](glibc.Dockerfile) adds DNSSEC validation, IDNA2008 domain names, and Lua DHCP lease hooks.

To validate DNS replies, configure `--dnssec`, trust anchors, and DNSSEC-capable upstream servers.
For Lua lease hooks, supply a script with `--dhcp-luascript`.

The archive contains `sbin/dnsmasq`.

```sh
./dist/dnsmasq/sbin/dnsmasq -v
./dist/dnsmasq/sbin/dnsmasq --help
```

## glibc static PIE

For a native Linux rootless BuildKit export:

```sh
go tool task download -- dnsmasq
go tool task build:glibc -- dnsmasq --output type=local,dest=dist/dnsmasq
```

The [glibc Dockerfile](glibc.Dockerfile) checks static linkage and version output in UBI 10, CentOS, and Alpine.
These checks do not establish compatibility with older kernels or NSS configurations that load external modules.
