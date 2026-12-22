ARG GLIBC_BUILD_IMAGE
ARG UBI10_VERIFY_IMAGE
ARG CENTOS_VERIFY_IMAGE
ARG ALPINE_VERIFY_IMAGE
ARG TARGET_PREFIX=/home/nobody

FROM ${GLIBC_BUILD_IMAGE} AS build
ARG TARGETARCH
ARG BUILD_TARGET=monit
ARG MONIT_VERSION
ARG TARGET_PREFIX

RUN getconf GNU_LIBC_VERSION | grep -E '^glibc [0-9]'

WORKDIR /build
RUN --mount=type=cache,id=monit-glibc-apt-archives-${TARGETARCH},sharing=locked,target=/var/cache/apt \
    --mount=type=cache,id=monit-glibc-apt-lists-${TARGETARCH},sharing=locked,target=/var/lib/apt/lists \
    rm -f /etc/apt/apt.conf.d/docker-clean && \
    apt-get update && \
    apt-get install -y --no-install-recommends build-essential libcrypt-dev libssl-dev libzstd-dev zlib1g-dev flex byacc
ADD ".cache/downloads/monit/monit-${MONIT_VERSION}.tar.gz" /build/
WORKDIR "/build/monit-${MONIT_VERSION}"
RUN ./configure \
    --prefix=${TARGET_PREFIX} \
    --without-pam \
    --with-largefiles
RUN make "-j$(nproc)"
RUN mkdir -p ${TARGET_PREFIX}/bin
RUN find src -name '*.o' -not -path '*/.*' -exec ar rcs libsrc.a {} +
RUN find libmonit/src -name '*.o' -not -path '*/.*' -exec ar rcs liblibmonit.a {} +
RUN gcc -static-pie -o ${TARGET_PREFIX}/bin/monit \
        -Wl,--whole-archive libsrc.a liblibmonit.a -Wl,--no-whole-archive \
        -lssl -lcrypto -lzstd -lz -lcrypt \
        -lpthread -lresolv -ldl -lm

FROM ${UBI10_VERIFY_IMAGE} AS verify
SHELL ["/bin/bash", "-eo", "pipefail", "-c"]
ARG GLIBC_MAX_LINUX_ABI
ARG TARGETARCH
ARG BUILD_TARGET=monit
ARG TARGET_PREFIX
RUN --mount=type=cache,id=monit-glibc-dnf-${TARGETARCH},sharing=locked,target=/var/cache/dnf \
    microdnf -y install file binutils strace
COPY --from=build ${TARGET_PREFIX} ${TARGET_PREFIX}
RUN test -x "${TARGET_PREFIX}/bin/monit"
RUN file -b "${TARGET_PREFIX}/bin/monit" | grep '^ELF '
RUN abi=$(LC_ALL=C readelf -nW "${TARGET_PREFIX}/bin/monit" | sed -n 's/.*OS: Linux, ABI: \([0-9.]*\).*/\1/p') && \
    test -n "$abi" && \
    echo "Linux ABI: $abi (maximum ${GLIBC_MAX_LINUX_ABI})" && \
    { echo "$abi"; echo "$GLIBC_MAX_LINUX_ABI"; } | sort -V -C
RUN readelf -l "${TARGET_PREFIX}/bin/monit" | ( ! grep INTERP )
RUN readelf -d "${TARGET_PREFIX}/bin/monit" | ( ! grep '(NEEDED)' )
RUN timeout --kill-after=5s 30s strace "${TARGET_PREFIX}/bin/monit" -V

FROM ${CENTOS_VERIFY_IMAGE} AS verify-centos
SHELL ["/bin/bash", "-eo", "pipefail", "-c"]
ARG TARGETARCH
ARG CENTOS_VERIFY_IMAGE
ARG TARGET_PREFIX
RUN sed -ri '/^\[base\]/,/^\[/s/^mirrorlist=/#mirrorlist=/' /etc/yum.repos.d/CentOS-Base.repo
RUN sed -ri '/^\[base\]/,/^\[/s|^#?baseurl=https?://mirror\.centos\.org/(centos/)?(altarch/)?\$releasever/|baseurl=https://vault.centos.org/\2'"${CENTOS_VERIFY_IMAGE##*:}"'/|' /etc/yum.repos.d/CentOS-Base.repo
RUN --mount=type=cache,id=monit-glibc-yum-${TARGETARCH},sharing=locked,target=/var/cache/yum \
    yum -y --disablerepo='*' --enablerepo=base --setopt=base.gpgcheck=1 install file binutils strace
COPY --from=verify ${TARGET_PREFIX} ${TARGET_PREFIX}
RUN test -x "${TARGET_PREFIX}/bin/monit"
RUN file -b "${TARGET_PREFIX}/bin/monit" | grep '^ELF '
RUN LC_ALL=C readelf -h "${TARGET_PREFIX}/bin/monit" | grep -E '^[[:space:]]*Type:[[:space:]]+(EXEC|DYN)([[:space:]]|$)'
RUN readelf -l "${TARGET_PREFIX}/bin/monit" | ( ! grep INTERP )
RUN readelf -d "${TARGET_PREFIX}/bin/monit" | ( ! grep '(NEEDED)' )
RUN timeout --kill-after=5s 30s strace "${TARGET_PREFIX}/bin/monit" -V

FROM ${ALPINE_VERIFY_IMAGE} AS verify-alpine
ARG TARGETARCH
ARG TARGET_PREFIX
RUN --mount=type=cache,id=monit-glibc-apk-${TARGETARCH},sharing=locked,target=/var/cache/apk \
    apk add coreutils strace
COPY --from=verify-centos ${TARGET_PREFIX} ${TARGET_PREFIX}
RUN --network=none timeout --kill-after=5s 30s strace -e trace=execve "${TARGET_PREFIX}/bin/monit" -V

FROM scratch

ARG TARGET_PREFIX

COPY --from=verify-alpine ${TARGET_PREFIX} .
EXPOSE 2812
ENTRYPOINT ["./bin/monit"]
CMD ["-I"]
