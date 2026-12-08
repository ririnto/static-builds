ARG UBI10_MINIMAL_VERSION
ARG CENTOS_VERSION
ARG TARGET_PREFIX=/home/nobody

FROM rust:1-trixie AS build
ARG TARGETARCH
ARG TARGET_PREFIX
ARG VECTOR_VERSION

RUN getconf GNU_LIBC_VERSION | grep -E '^glibc [0-9]'

WORKDIR /build
RUN --mount=type=cache,id=vector-glibc-apt-archives-${TARGETARCH},sharing=locked,target=/var/cache/apt \
    --mount=type=cache,id=vector-glibc-apt-lists-${TARGETARCH},sharing=locked,target=/var/lib/apt/lists \
    rm -f /etc/apt/apt.conf.d/docker-clean \
    && apt-get update \
    && apt-get install -y --no-install-recommends clang cmake libclang-dev pkgconf protobuf-compiler
ADD "https://github.com/vectordotdev/vector/archive/refs/tags/v${VECTOR_VERSION}.tar.gz" /build/source.tar.gz
RUN tar -xzf /build/source.tar.gz -C /build
WORKDIR "/build/vector-${VECTOR_VERSION}"
RUN --mount=type=cache,id=vector-glibc-cargo-registry-${TARGETARCH},sharing=locked,target=/usr/local/cargo/registry \
    --mount=type=cache,id=vector-glibc-cargo-git-${TARGETARCH},sharing=locked,target=/usr/local/cargo/git \
    test "$TARGETARCH" = amd64 \
    && RUSTFLAGS="-C target-feature=+crt-static" CARGO_PROFILE_RELEASE_DEBUG=0 \
        cargo build --target x86_64-unknown-linux-gnu --release --locked \
        --bin vector --no-default-features --features default-cmake \
    && install -D target/x86_64-unknown-linux-gnu/release/vector "${TARGET_PREFIX}/bin/vector"

FROM redhat/ubi10-minimal:${UBI10_MINIMAL_VERSION} AS verify
SHELL ["/bin/bash", "-eo", "pipefail", "-c"]
ARG TARGETARCH
ARG BUILD_TARGET=vector
ARG TARGET_PREFIX
RUN --mount=type=cache,id=vector-glibc-dnf-${TARGETARCH},sharing=locked,target=/var/cache/dnf \
    microdnf -y install file binutils strace
COPY --from=build ${TARGET_PREFIX} ${TARGET_PREFIX}
# Use readelf for linkage because older file versions mislabel static PIE.
RUN test "$TARGETARCH" = amd64
RUN test -x "${TARGET_PREFIX}/bin/vector"
RUN file -b "${TARGET_PREFIX}/bin/vector" | grep '^ELF '
RUN readelf -nW "${TARGET_PREFIX}/bin/vector" | grep -F NT_GNU_ABI_TAG
RUN readelf -l "${TARGET_PREFIX}/bin/vector" | ( ! grep INTERP )
RUN readelf -d "${TARGET_PREFIX}/bin/vector" | ( ! grep '(NEEDED)' )
RUN timeout --kill-after=5s 30s strace "${TARGET_PREFIX}/bin/vector" --version
RUN "${TARGET_PREFIX}/bin/vector" list

FROM centos:${CENTOS_VERSION} AS verify-centos
SHELL ["/bin/bash", "-eo", "pipefail", "-c"]
ARG TARGETARCH
ARG CENTOS_VERSION
ARG TARGET_PREFIX
RUN sed -ri '/^\[base\]/,/^\[/s/^mirrorlist=/#mirrorlist=/' /etc/yum.repos.d/CentOS-Base.repo
RUN sed -ri '/^\[base\]/,/^\[/s|^#?baseurl=https?://mirror\.centos\.org/(centos/)?(altarch/)?\$releasever/|baseurl=https://vault.centos.org/\2'"${CENTOS_VERSION}"'/|' /etc/yum.repos.d/CentOS-Base.repo
RUN --mount=type=cache,id=vector-glibc-yum-${TARGETARCH},sharing=locked,target=/var/cache/yum \
    yum -y --disablerepo='*' --enablerepo=base --setopt=base.gpgcheck=1 install file binutils strace
COPY --from=verify ${TARGET_PREFIX} ${TARGET_PREFIX}
# Use readelf for linkage because older file versions mislabel static PIE.
RUN test "$TARGETARCH" = amd64
RUN test -x "${TARGET_PREFIX}/bin/vector"
RUN file -b "${TARGET_PREFIX}/bin/vector" | grep '^ELF '
RUN readelf -l "${TARGET_PREFIX}/bin/vector" | ( ! grep INTERP )
RUN readelf -d "${TARGET_PREFIX}/bin/vector" | ( ! grep '(NEEDED)' )
RUN timeout --kill-after=5s 30s strace "${TARGET_PREFIX}/bin/vector" --version
RUN "${TARGET_PREFIX}/bin/vector" list

FROM scratch

ARG TARGET_PREFIX

COPY --from=verify-centos ${TARGET_PREFIX} .
EXPOSE 8686
ENTRYPOINT ["./bin/vector"]
CMD ["--config", "/etc/vector/vector.yaml"]
