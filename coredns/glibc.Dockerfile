ARG GLIBC_BUILD_IMAGE
ARG UBI10_VERIFY_IMAGE
ARG CENTOS_VERIFY_IMAGE
ARG ALPINE_VERIFY_IMAGE
ARG TARGET_PREFIX=/home/nobody

FROM ${GLIBC_BUILD_IMAGE} AS build
ARG TARGETARCH
ARG BUILD_TARGET=coredns
ARG COREDNS_VERSION
ARG TARGET_PREFIX

RUN getconf GNU_LIBC_VERSION | grep -E '^glibc [0-9]'

WORKDIR /build
ADD ".cache/downloads/coredns/coredns-${COREDNS_VERSION}.tar.gz" /build/
WORKDIR "/build/coredns-${COREDNS_VERSION}"
RUN --mount=type=cache,id=coredns-glibc-go-build-${TARGETARCH},sharing=locked,target=/root/.cache/go-build \
    --mount=type=cache,id=coredns-glibc-go-modules-${TARGETARCH},sharing=locked,target=/go/pkg/mod \
    make coredns \
        GOTOOLCHAIN=local \
        CGO_ENABLED=0 \
        BUILDOPTS="-v -trimpath"

FROM ${UBI10_VERIFY_IMAGE} AS verify
SHELL ["/bin/bash", "-eo", "pipefail", "-c"]
ARG TARGETARCH
ARG BUILD_TARGET=coredns
ARG COREDNS_VERSION
ARG TARGET_PREFIX
RUN --mount=type=cache,id=coredns-glibc-dnf-${TARGETARCH},sharing=locked,target=/var/cache/dnf \
    microdnf -y install file binutils strace
COPY --from=build /build/coredns-${COREDNS_VERSION}/coredns ${TARGET_PREFIX}/coredns
RUN test -x "${TARGET_PREFIX}/coredns"
RUN file -b "${TARGET_PREFIX}/coredns" | grep '^ELF '
RUN readelf -l "${TARGET_PREFIX}/coredns" | ( ! grep INTERP )
RUN readelf -d "${TARGET_PREFIX}/coredns" | ( ! grep '(NEEDED)' )
RUN timeout --kill-after=5s 30s strace "${TARGET_PREFIX}/coredns" -version
RUN "${TARGET_PREFIX}/coredns" -plugins

FROM ${CENTOS_VERIFY_IMAGE} AS verify-centos
SHELL ["/bin/bash", "-eo", "pipefail", "-c"]
ARG TARGETARCH
ARG CENTOS_VERIFY_IMAGE
ARG TARGET_PREFIX
RUN sed -ri '/^\[base\]/,/^\[/s/^mirrorlist=/#mirrorlist=/' /etc/yum.repos.d/CentOS-Base.repo
RUN sed -ri '/^\[base\]/,/^\[/s|^#?baseurl=https?://mirror\.centos\.org/(centos/)?(altarch/)?\$releasever/|baseurl=https://vault.centos.org/\2'"${CENTOS_VERIFY_IMAGE##*:}"'/|' /etc/yum.repos.d/CentOS-Base.repo
RUN --mount=type=cache,id=coredns-glibc-yum-${TARGETARCH},sharing=locked,target=/var/cache/yum \
    yum -y --disablerepo='*' --enablerepo=base --setopt=base.gpgcheck=1 install file binutils strace
COPY --from=verify ${TARGET_PREFIX} ${TARGET_PREFIX}
RUN test -x "${TARGET_PREFIX}/coredns"
RUN file -b "${TARGET_PREFIX}/coredns" | grep '^ELF '
RUN LC_ALL=C readelf -h "${TARGET_PREFIX}/coredns" | grep -E '^[[:space:]]*Type:[[:space:]]+(EXEC|DYN)([[:space:]]|$)'
RUN readelf -l "${TARGET_PREFIX}/coredns" | ( ! grep INTERP )
RUN readelf -d "${TARGET_PREFIX}/coredns" | ( ! grep '(NEEDED)' )
RUN timeout --kill-after=5s 30s strace "${TARGET_PREFIX}/coredns" -version
RUN "${TARGET_PREFIX}/coredns" -plugins

FROM ${ALPINE_VERIFY_IMAGE} AS verify-alpine
ARG TARGETARCH
ARG TARGET_PREFIX
RUN --mount=type=cache,id=coredns-glibc-apk-${TARGETARCH},sharing=locked,target=/var/cache/apk \
    apk add coreutils strace
COPY --from=verify-centos ${TARGET_PREFIX} ${TARGET_PREFIX}
RUN --network=none timeout --kill-after=5s 30s strace -e trace=execve "${TARGET_PREFIX}/coredns" -version

FROM scratch

ARG TARGET_PREFIX

COPY --from=verify-alpine ${TARGET_PREFIX} .
EXPOSE 53 53/udp
ENTRYPOINT ["./coredns"]
