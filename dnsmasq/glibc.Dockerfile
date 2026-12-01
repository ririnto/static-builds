# syntax=docker/dockerfile:1
ARG ALPINE_VERSION
ARG DNSMASQ_GLIBC_SYSROOT_IMAGE
ARG RUNTIME_IMAGE=scratch
ARG CENTOS_7_IMAGE=scratch
ARG UBI_9_IMAGE=scratch
ARG DEBIAN_9_IMAGE=scratch
ARG DEBIAN_11_IMAGE=scratch
ARG DEBIAN_13_IMAGE=scratch
ARG ALPINE_323_IMAGE=scratch
ARG ALPINE_324_IMAGE=scratch

FROM ${DNSMASQ_GLIBC_SYSROOT_IMAGE} AS glibc-sysroot
WORKDIR /packages
RUN set -eu; \
    apt-get update; \
    apt-get download libc6-dev linux-libc-dev libgcc-14-dev; \
    for package in ./*.deb; do \
        dpkg-deb -f "$package" Package Version Architecture; \
        dpkg-deb -x "$package" /sysroot; \
    done

FROM alpine:${ALPINE_VERSION} AS compile-glibc
ARG TARGETARCH
ARG DNSMASQ_VERSION
WORKDIR /build
RUN --mount=type=cache,id=dnsmasq-glibc-apk-${TARGETARCH},sharing=locked,target=/var/cache/apk \
    apk add build-base coreutils binutils strace
COPY --from=glibc-sysroot /sysroot /sysroot
ADD ".cache/downloads/dnsmasq/dnsmasq-${DNSMASQ_VERSION}.tar.gz" /build/
WORKDIR "/build/dnsmasq-${DNSMASQ_VERSION}"
RUN set -eu; \
    case "$TARGETARCH" in \
        amd64) \
            multiarch=x86_64-linux-gnu ;; \
        arm64) \
            multiarch=aarch64-linux-gnu ;; \
        *) \
            echo "Unsupported dnsmasq glibc architecture: $TARGETARCH" >&2; \
            exit 1 ;; \
    esac; \
    libc="/sysroot/usr/lib/$multiarch"; \
    libgcc="/sysroot/usr/lib/gcc/$multiarch/14"; \
    gcc_headers=$(gcc -print-file-name=include); \
    make "-j$(nproc)" CC=gcc PREFIX=/out \
        CFLAGS="-O2 -pipe -fPIE -fstack-protector-strong -fstack-clash-protection -ffunction-sections -fdata-sections -fno-delete-null-pointer-checks -fno-strict-overflow -fno-strict-aliasing -ftrivial-auto-var-init=zero -Wformat -Wformat=2 -Werror=format-security -nostdinc -isystem $gcc_headers -isystem /sysroot/usr/include/$multiarch -isystem /sysroot/usr/include" \
        LDFLAGS="-static-pie -nostdlib -Wl,-z,relro,-z,now,-z,noexecstack,-z,separate-code,--as-needed,--gc-sections $libc/rcrt1.o $libc/crti.o $libgcc/crtbeginS.o" \
        LIBS="-Wl,--start-group $libc/libc.a $libgcc/libgcc.a $libgcc/libgcc_eh.a -Wl,--end-group $libgcc/crtendS.o $libc/crtn.o" \
        install
RUN --network=none set -eu; \
    header=$(readelf -W -h /out/sbin/dnsmasq); \
    printf '%s\n' "$header" | grep -E '^[[:space:]]*Type:[[:space:]]+DYN([[:space:]]|$)'; \
    segments=$(readelf -W -l /out/sbin/dnsmasq); \
    dynamic=$(readelf -W -d /out/sbin/dnsmasq); \
    if printf '%s\n' "$segments" | grep -w INTERP; then \
        exit 1; \
    fi; \
    if printf '%s\n' "$dynamic" | grep -F '(NEEDED)'; then \
        exit 1; \
    fi; \
    timeout --kill-after=5s 30s strace -qq -e trace=execve,openat /out/sbin/dnsmasq -v

FROM scratch AS build-glibc
COPY --from=compile-glibc /out/sbin/dnsmasq /sbin/dnsmasq

FROM alpine:${ALPINE_VERSION} AS verify-glibc-nss
COPY --from=build-glibc /sbin/dnsmasq /proof/dnsmasq
RUN --network=none set -eu; \
    mkdir -p /proof/etc /proof/dev; \
    cp /etc/passwd /etc/group /proof/etc/; \
    printf 'hosts: files\npasswd: files\ngroup: files\n' > /proof/etc/nsswitch.conf; \
    echo '127.0.0.1 present.sb-test.invalid' > /proof/etc/hosts; \
    dd if=/dev/urandom of=/proof/dev/urandom bs=1024 count=1; \
    touch /proof/dev/null; \
    chroot /proof /dnsmasq --test --conf-file=/dev/null --server=present.sb-test.invalid; \
    absent=0; \
    chroot /proof /dnsmasq --test --conf-file=/dev/null --server=absent.sb-test.invalid || absent=$?; \
    printf 'present=0 absent=%s\n' "$absent"; \
    test "$absent" -eq 1; \
    touch /verified

FROM ${RUNTIME_IMAGE} AS verify-glibc-runtime
COPY --from=build-glibc /sbin/dnsmasq /dnsmasq
RUN --network=none ["/dnsmasq", "-v"]

FROM ${CENTOS_7_IMAGE} AS centos-7
COPY --from=build-glibc /sbin/dnsmasq /dnsmasq
RUN --network=none /dnsmasq -v && touch /verified

FROM ${UBI_9_IMAGE} AS ubi-9
COPY --from=build-glibc /sbin/dnsmasq /dnsmasq
RUN --network=none /dnsmasq -v && touch /verified

FROM ${DEBIAN_9_IMAGE} AS debian-9
COPY --from=build-glibc /sbin/dnsmasq /dnsmasq
RUN --network=none /dnsmasq -v && touch /verified

FROM ${DEBIAN_11_IMAGE} AS debian-11
COPY --from=build-glibc /sbin/dnsmasq /dnsmasq
RUN --network=none /dnsmasq -v && touch /verified

FROM ${DEBIAN_13_IMAGE} AS debian-13
COPY --from=build-glibc /sbin/dnsmasq /dnsmasq
RUN --network=none /dnsmasq -v && touch /verified

FROM ${ALPINE_323_IMAGE} AS alpine-3-23
COPY --from=build-glibc /sbin/dnsmasq /dnsmasq
RUN --network=none /dnsmasq -v && touch /verified

FROM ${ALPINE_324_IMAGE} AS alpine-3-24
COPY --from=build-glibc /sbin/dnsmasq /dnsmasq
RUN --network=none /dnsmasq -v && touch /verified

FROM scratch AS verify-runtime-matrix
COPY --from=verify-glibc-nss /verified /nss-files
COPY --from=centos-7 /verified /centos-7
COPY --from=ubi-9 /verified /ubi-9
COPY --from=debian-9 /verified /debian-9
COPY --from=debian-11 /verified /debian-11
COPY --from=debian-13 /verified /debian-13
COPY --from=alpine-3-23 /verified /alpine-3-23
COPY --from=alpine-3-24 /verified /alpine-3-24
