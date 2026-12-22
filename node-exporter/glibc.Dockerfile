ARG GLIBC_BUILD_IMAGE
ARG UBI10_VERIFY_IMAGE
ARG CENTOS_VERIFY_IMAGE
ARG ALPINE_VERIFY_IMAGE
ARG TARGET_PREFIX=/out

FROM ${GLIBC_BUILD_IMAGE} AS build
ARG TARGETARCH
ARG NODE_EXPORTER_VERSION
ARG TARGET_PREFIX

RUN getconf GNU_LIBC_VERSION | grep -E '^glibc [0-9]'

WORKDIR /build
ADD ".cache/downloads/node-exporter/node-exporter-${NODE_EXPORTER_VERSION}.tar.gz" /build/
WORKDIR "/build/node_exporter-${NODE_EXPORTER_VERSION}"
RUN --mount=type=cache,id=node-exporter-glibc-go-build-${TARGETARCH},sharing=locked,target=/root/.cache/go-build \
    --mount=type=cache,id=node-exporter-glibc-go-modules-${TARGETARCH},sharing=locked,target=/go/pkg/mod \
    CGO_ENABLED=0 GOOS=linux GOARCH="${TARGETARCH}" GOTOOLCHAIN=local \
    go build -buildvcs=false -mod=readonly -trimpath \
        -ldflags "-X github.com/prometheus/common/version.Version=${NODE_EXPORTER_VERSION}" \
        -o "${TARGET_PREFIX}/bin/node_exporter" .
RUN install -m 0644 LICENSE NOTICE "${TARGET_PREFIX}"

FROM ${UBI10_VERIFY_IMAGE} AS verify
SHELL ["/bin/bash", "-eo", "pipefail", "-c"]
ARG TARGETARCH
ARG NODE_EXPORTER_VERSION
ARG TARGET_PREFIX
RUN --mount=type=cache,id=node-exporter-glibc-dnf-${TARGETARCH},sharing=locked,target=/var/cache/dnf \
    microdnf -y install file binutils strace
COPY --from=build ${TARGET_PREFIX} ${TARGET_PREFIX}
RUN test -x "${TARGET_PREFIX}/bin/node_exporter"
RUN file -b "${TARGET_PREFIX}/bin/node_exporter" | grep '^ELF '
RUN readelf -l "${TARGET_PREFIX}/bin/node_exporter" | ( ! grep INTERP )
RUN readelf -d "${TARGET_PREFIX}/bin/node_exporter" | ( ! grep '(NEEDED)' )
RUN timeout --kill-after=5s 30s strace -qq -e trace=execve "${TARGET_PREFIX}/bin/node_exporter" --version 2>&1 \
    | grep -F "node_exporter, version ${NODE_EXPORTER_VERSION} "

FROM ${CENTOS_VERIFY_IMAGE} AS verify-centos
SHELL ["/bin/bash", "-eo", "pipefail", "-c"]
ARG TARGETARCH
ARG CENTOS_VERIFY_IMAGE
ARG TARGET_PREFIX
ARG NODE_EXPORTER_VERSION
RUN sed -ri '/^\[base\]/,/^\[/s/^mirrorlist=/#mirrorlist=/' /etc/yum.repos.d/CentOS-Base.repo
RUN sed -ri '/^\[base\]/,/^\[/s|^#?baseurl=https?://mirror\.centos\.org/(centos/)?(altarch/)?\$releasever/|baseurl=https://vault.centos.org/\2'"${CENTOS_VERIFY_IMAGE##*:}"'/|' /etc/yum.repos.d/CentOS-Base.repo
RUN --mount=type=cache,id=node-exporter-glibc-yum-${TARGETARCH},sharing=locked,target=/var/cache/yum \
    yum -y --disablerepo='*' --enablerepo=base --setopt=base.gpgcheck=1 install file binutils strace
COPY --from=verify ${TARGET_PREFIX} ${TARGET_PREFIX}
RUN test -x "${TARGET_PREFIX}/bin/node_exporter"
RUN file -b "${TARGET_PREFIX}/bin/node_exporter" | grep '^ELF '
RUN LC_ALL=C readelf -h "${TARGET_PREFIX}/bin/node_exporter" | grep -E '^[[:space:]]*Type:[[:space:]]+(EXEC|DYN)([[:space:]]|$)'
RUN readelf -l "${TARGET_PREFIX}/bin/node_exporter" | ( ! grep INTERP )
RUN readelf -d "${TARGET_PREFIX}/bin/node_exporter" | ( ! grep '(NEEDED)' )
RUN timeout --kill-after=5s 30s strace -qq -e trace=execve "${TARGET_PREFIX}/bin/node_exporter" --version 2>&1 \
    | grep -F "node_exporter, version ${NODE_EXPORTER_VERSION} "

FROM ${ALPINE_VERIFY_IMAGE} AS verify-alpine
ARG TARGETARCH
ARG TARGET_PREFIX
RUN --mount=type=cache,id=node-exporter-glibc-apk-${TARGETARCH},sharing=locked,target=/var/cache/apk \
    apk add coreutils strace
COPY --from=verify-centos ${TARGET_PREFIX} ${TARGET_PREFIX}
RUN --network=none timeout --kill-after=5s 30s strace -e trace=execve "${TARGET_PREFIX}/bin/node_exporter" --version

FROM scratch
ARG TARGET_PREFIX
COPY --from=verify-alpine ${TARGET_PREFIX} .
EXPOSE 9100
ENTRYPOINT ["./bin/node_exporter"]
