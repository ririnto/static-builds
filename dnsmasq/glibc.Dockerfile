ARG GLIBC_BUILD_IMAGE
ARG UBI10_VERIFY_IMAGE
ARG CENTOS_VERIFY_IMAGE
ARG ALPINE_VERIFY_IMAGE
ARG TARGET_PREFIX=/home/nobody

FROM ${GLIBC_BUILD_IMAGE} AS build
ARG TARGETARCH
ARG DNSMASQ_VERSION

RUN getconf GNU_LIBC_VERSION | grep -E '^glibc [0-9]'

WORKDIR /build
RUN --mount=type=cache,id=dnsmasq-glibc-apt-archives-${TARGETARCH},sharing=locked,target=/var/cache/apt \
    --mount=type=cache,id=dnsmasq-glibc-apt-lists-${TARGETARCH},sharing=locked,target=/var/lib/apt/lists \
    rm -f /etc/apt/apt.conf.d/docker-clean && \
    apt-get update && \
    apt-get install -y --no-install-recommends \
        build-essential libgmp-dev libidn2-dev liblua5.4-dev libunistring-dev nettle-dev pkgconf
ADD ".cache/downloads/dnsmasq/dnsmasq-${DNSMASQ_VERSION}.tar.gz" /build/
WORKDIR "/build/dnsmasq-${DNSMASQ_VERSION}"
RUN set -eu; \
    make "-j$(nproc)" CC=gcc PREFIX=/out LUA=lua5.4 \
        COPTS="-DHAVE_DNSSEC -DHAVE_LIBIDN2 -DHAVE_LUASCRIPT" \
        LIBS="-lnettle -lunistring -lm -ldl" \
        CFLAGS="-O2 -pipe -fPIE -fstack-protector-strong -fstack-clash-protection -ffunction-sections -fdata-sections -fno-delete-null-pointer-checks -fno-strict-overflow -fno-strict-aliasing -ftrivial-auto-var-init=zero -Wformat -Wformat=2 -Werror=format-security" \
        LDFLAGS="-static-pie -Wl,-z,relro,-z,now,-z,noexecstack,-z,separate-code,--as-needed,--gc-sections" \
        install

FROM ${UBI10_VERIFY_IMAGE} AS verify
SHELL ["/bin/bash", "-eo", "pipefail", "-c"]
ARG GLIBC_MAX_LINUX_ABI
ARG TARGETARCH
ARG BUILD_TARGET=dnsmasq
ARG TARGET_PREFIX
RUN --mount=type=cache,id=dnsmasq-glibc-dnf-${TARGETARCH},sharing=locked,target=/var/cache/dnf \
    microdnf -y install file binutils strace
COPY --from=build /out/sbin/dnsmasq ${TARGET_PREFIX}/sbin/dnsmasq
RUN test -x "${TARGET_PREFIX}/sbin/dnsmasq"
RUN file -b "${TARGET_PREFIX}/sbin/dnsmasq" | grep '^ELF '
RUN LC_ALL=C readelf -h "${TARGET_PREFIX}/sbin/dnsmasq" | grep -E '^[[:space:]]*Type:[[:space:]]+DYN([[:space:]]|$)'
RUN abi=$(LC_ALL=C readelf -nW "${TARGET_PREFIX}/sbin/dnsmasq" | sed -n 's/.*OS: Linux, ABI: \([0-9.]*\).*/\1/p') && \
    test -n "$abi" && \
    echo "Linux ABI: $abi (maximum ${GLIBC_MAX_LINUX_ABI})" && \
    { echo "$abi"; echo "$GLIBC_MAX_LINUX_ABI"; } | sort -V -C
RUN readelf -l "${TARGET_PREFIX}/sbin/dnsmasq" | ( ! grep INTERP )
RUN readelf -d "${TARGET_PREFIX}/sbin/dnsmasq" | ( ! grep '(NEEDED)' )
RUN timeout --kill-after=5s 30s strace "${TARGET_PREFIX}/sbin/dnsmasq" -v
RUN echo "nobody:x:65534:" > /etc/group
RUN echo "nobody:x:65534:65534:nobody:/home/nobody:/sbin/nologin" > /etc/passwd

FROM ${CENTOS_VERIFY_IMAGE} AS verify-centos
SHELL ["/bin/bash", "-eo", "pipefail", "-c"]
ARG TARGETARCH
ARG CENTOS_VERIFY_IMAGE
ARG TARGET_PREFIX
RUN sed -ri '/^\[base\]/,/^\[/s/^mirrorlist=/#mirrorlist=/' /etc/yum.repos.d/CentOS-Base.repo
RUN sed -ri '/^\[base\]/,/^\[/s|^#?baseurl=https?://mirror\.centos\.org/(centos/)?(altarch/)?\$releasever/|baseurl=https://vault.centos.org/\2'"${CENTOS_VERIFY_IMAGE##*:}"'/|' /etc/yum.repos.d/CentOS-Base.repo
RUN --mount=type=cache,id=dnsmasq-glibc-yum-${TARGETARCH},sharing=locked,target=/var/cache/yum \
    yum -y --disablerepo='*' --enablerepo=base --setopt=base.gpgcheck=1 install file binutils strace
COPY --from=verify ${TARGET_PREFIX} ${TARGET_PREFIX}
RUN test -x "${TARGET_PREFIX}/sbin/dnsmasq"
RUN file -b "${TARGET_PREFIX}/sbin/dnsmasq" | grep '^ELF '
RUN LC_ALL=C readelf -h "${TARGET_PREFIX}/sbin/dnsmasq" | grep -E '^[[:space:]]*Type:[[:space:]]+(EXEC|DYN)([[:space:]]|$)'
RUN readelf -l "${TARGET_PREFIX}/sbin/dnsmasq" | ( ! grep INTERP )
RUN readelf -d "${TARGET_PREFIX}/sbin/dnsmasq" | ( ! grep '(NEEDED)' )
RUN timeout --kill-after=5s 30s strace "${TARGET_PREFIX}/sbin/dnsmasq" -v

FROM ${ALPINE_VERIFY_IMAGE} AS verify-alpine
ARG TARGETARCH
ARG TARGET_PREFIX
RUN --mount=type=cache,id=dnsmasq-glibc-apk-${TARGETARCH},sharing=locked,target=/var/cache/apk \
    apk add coreutils strace
COPY --from=verify-centos ${TARGET_PREFIX} ${TARGET_PREFIX}
RUN --network=none timeout --kill-after=5s 30s strace -e trace=execve "${TARGET_PREFIX}/sbin/dnsmasq" -v

FROM scratch

ARG TARGET_PREFIX

COPY --from=verify-alpine ${TARGET_PREFIX} .
COPY --from=verify /etc/passwd /etc/group /etc/
EXPOSE 53 53/udp 67/udp
ENTRYPOINT ["./sbin/dnsmasq"]
CMD ["-k"]
