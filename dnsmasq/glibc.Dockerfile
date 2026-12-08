ARG MUSL_BUILD_IMAGE
ARG GLIBC_BUILD_IMAGE
ARG UBI_VERIFY_IMAGE
ARG CENTOS_VERIFY_IMAGE
ARG TARGET_PREFIX=/home/nobody
ARG RUNTIME_IMAGE=scratch
ARG CENTOS_7_IMAGE=scratch
ARG UBI_9_IMAGE=scratch
ARG DEBIAN_9_IMAGE=scratch
ARG DEBIAN_11_IMAGE=scratch
ARG DEBIAN_13_IMAGE=scratch
ARG ALPINE_323_IMAGE=scratch
ARG ALPINE_324_IMAGE=scratch

FROM ${GLIBC_BUILD_IMAGE} AS compile-glibc
ARG TARGETARCH
ARG DNSMASQ_VERSION

RUN getconf GNU_LIBC_VERSION | grep -E '^glibc [0-9]'

WORKDIR /build
RUN --mount=type=cache,id=dnsmasq-glibc-apt-archives-${TARGETARCH},sharing=locked,target=/var/cache/apt \
    --mount=type=cache,id=dnsmasq-glibc-apt-lists-${TARGETARCH},sharing=locked,target=/var/lib/apt/lists \
    rm -f /etc/apt/apt.conf.d/docker-clean \
    && apt-get update \
    && apt-get install -y --no-install-recommends build-essential strace
ADD ".cache/downloads/dnsmasq/dnsmasq-${DNSMASQ_VERSION}.tar.gz" /build/
WORKDIR "/build/dnsmasq-${DNSMASQ_VERSION}"
RUN set -eu; \
    make "-j$(nproc)" CC=gcc PREFIX=/out \
        CFLAGS="-O2 -pipe -fPIE -fstack-protector-strong -fstack-clash-protection -ffunction-sections -fdata-sections -fno-delete-null-pointer-checks -fno-strict-overflow -fno-strict-aliasing -ftrivial-auto-var-init=zero -Wformat -Wformat=2 -Werror=format-security" \
        LDFLAGS="-static-pie -Wl,-z,relro,-z,now,-z,noexecstack,-z,separate-code,--as-needed,--gc-sections" \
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

FROM ${MUSL_BUILD_IMAGE} AS verify-glibc-nss
COPY --from=build-glibc /sbin/dnsmasq /proof/dnsmasq
RUN --network=none set -eu; \
    mkdir -p /proof/etc /proof/dev; \
    cp /etc/passwd /etc/group /proof/etc/; \
    { echo 'hosts: files'; echo 'passwd: files'; echo 'group: files'; } > /proof/etc/nsswitch.conf; \
    echo '127.0.0.1 present.sb-test.invalid' > /proof/etc/hosts; \
    dd if=/dev/urandom of=/proof/dev/urandom bs=1024 count=1; \
    touch /proof/dev/null; \
    chroot /proof /dnsmasq --test --conf-file=/dev/null --server=present.sb-test.invalid; \
    absent=0; \
    chroot /proof /dnsmasq --test --conf-file=/dev/null --server=absent.sb-test.invalid || absent=$?; \
    echo "present=0 absent=$absent"; \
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

FROM ${UBI_VERIFY_IMAGE} AS verify
SHELL ["/bin/bash", "-eo", "pipefail", "-c"]
ARG GLIBC_MAX_LINUX_ABI
ARG TARGETARCH
ARG BUILD_TARGET=dnsmasq
ARG TARGET_PREFIX
RUN --mount=type=cache,id=dnsmasq-glibc-dnf-${TARGETARCH},sharing=locked,target=/var/cache/dnf \
    microdnf -y install file binutils strace
COPY --from=build-glibc /sbin/ ${TARGET_PREFIX}/sbin/
RUN test -x "${TARGET_PREFIX}/sbin/dnsmasq"
RUN file -b "${TARGET_PREFIX}/sbin/dnsmasq" | grep '^ELF '
RUN abi=$(LC_ALL=C readelf -nW "${TARGET_PREFIX}/sbin/dnsmasq" | sed -n 's/.*OS: Linux, ABI: \([0-9.]*\).*/\1/p') \
    && test -n "$abi" \
    && echo "Linux ABI: $abi (maximum ${GLIBC_MAX_LINUX_ABI})" \
    && { echo "$abi"; echo "$GLIBC_MAX_LINUX_ABI"; } | sort -V -C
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

FROM scratch

ARG TARGET_PREFIX

COPY --from=verify-centos ${TARGET_PREFIX} .
COPY --from=verify /etc/passwd /etc/group /etc/
EXPOSE 53 53/udp 67/udp
ENTRYPOINT ["./sbin/dnsmasq"]
CMD ["-k"]
