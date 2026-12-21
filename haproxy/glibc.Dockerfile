ARG GLIBC_BUILD_IMAGE
ARG UBI10_VERIFY_IMAGE
ARG CENTOS_VERIFY_IMAGE
ARG TARGET_PREFIX=/home/nobody
ARG HARDENING_CFLAGS="-O2 -pipe -fPIC -fstack-protector-strong -fstack-clash-protection -ffunction-sections -fdata-sections -ftrivial-auto-var-init=zero"

FROM ${GLIBC_BUILD_IMAGE} AS otel-base
ARG TARGETARCH
ARG BUILD_TARGET=haproxy

RUN getconf GNU_LIBC_VERSION | grep -E '^glibc [0-9]'

RUN --mount=type=cache,id=haproxy-glibc-apt-archives-${TARGETARCH},sharing=locked,target=/var/cache/apt \
    --mount=type=cache,id=haproxy-glibc-apt-lists-${TARGETARCH},sharing=locked,target=/var/lib/apt/lists \
    rm -f /etc/apt/apt.conf.d/docker-clean && \
    apt-get update && \
    apt-get install -y --no-install-recommends build-essential ca-certificates cmake git patch perl pkgconf python3 libssl-dev zlib1g-dev

FROM otel-base AS otel-abseil
ARG ABSEIL_CPP_VERSION
ARG HARDENING_CFLAGS
ADD ".cache/downloads/haproxy/abseil-cpp-${ABSEIL_CPP_VERSION}.tar.gz" /build/
RUN cmake -S "/build/abseil-cpp-${ABSEIL_CPP_VERSION}" -B /build/abseil-build \
        -DCMAKE_INSTALL_PREFIX=/opt \
        -DCMAKE_CXX_FLAGS="${HARDENING_CFLAGS}" \
        -DCMAKE_CXX_STANDARD=17 \
        -DCMAKE_INSTALL_LIBDIR=lib \
        -DCMAKE_BUILD_TYPE=Release \
        -DBUILD_SHARED_LIBS=OFF \
        -DABSL_ENABLE_INSTALL=ON \
        -DABSL_PROPAGATE_CXX_STD=ON
RUN cmake --build /build/abseil-build --parallel "$(nproc)"
RUN cmake --install /build/abseil-build

FROM otel-base AS otel-protobuf
ARG PROTOBUF_VERSION
ARG HARDENING_CFLAGS
ADD ".cache/downloads/haproxy/protobuf-${PROTOBUF_VERSION}.tar.gz" /build/
COPY --from=otel-abseil /opt /opt
RUN cmake -S "/build/protobuf-${PROTOBUF_VERSION}" -B /build/protobuf-build \
        -DCMAKE_INSTALL_PREFIX=/opt \
        -DCMAKE_CXX_FLAGS="${HARDENING_CFLAGS}" \
        -DCMAKE_CXX_STANDARD=17 \
        -DCMAKE_INSTALL_LIBDIR=lib \
        -DCMAKE_BUILD_TYPE=Release \
        -DBUILD_SHARED_LIBS=OFF \
        -Dprotobuf_BUILD_TESTS=OFF \
        -Dprotobuf_ABSL_PROVIDER=package \
        -DZLIB_LIBRARY=/usr/lib/$(gcc -dumpmachine)/libz.a \
        -DZLIB_INCLUDE_DIR=/usr/include
RUN cmake --build /build/protobuf-build --parallel "$(nproc)"
RUN cmake --install /build/protobuf-build

FROM otel-base AS otel-rapidyaml
ARG RAPIDYAML_VERSION
ARG HARDENING_CFLAGS
ADD ".cache/downloads/haproxy/rapidyaml-${RAPIDYAML_VERSION}-src.tgz" /build/
RUN cmake -S "/build/rapidyaml.v${RAPIDYAML_VERSION}" -B /build/rapidyaml-build \
        -DCMAKE_INSTALL_PREFIX=/opt \
        -DCMAKE_C_FLAGS="${HARDENING_CFLAGS}" \
        -DCMAKE_CXX_FLAGS="${HARDENING_CFLAGS}" \
        -DCMAKE_CXX_STANDARD=17 \
        -DCMAKE_INSTALL_LIBDIR=lib \
        -DCMAKE_BUILD_TYPE=Release \
        -DBUILD_SHARED_LIBS=OFF \
        -DRYML_BUILD_TOOLS=OFF \
        -DRYML_BUILD_TESTS=OFF \
        -DRYML_BUILD_BENCHMARKS=OFF \
        -DRYML_BUILD_EXAMPLES=OFF \
        -DRYML_BUILD_C4C_TESTING=OFF \
        -DGIT=/bin/true
RUN cmake --build /build/rapidyaml-build --parallel "$(nproc)"
RUN cmake --install /build/rapidyaml-build

FROM otel-base AS otel-cpp
ARG TARGETARCH
ARG HAPROXY_OTEL_C_WRAPPER_VERSION
ARG OPENTELEMETRY_CPP_VERSION
ARG OPENTELEMETRY_PROTO_VERSION
ARG NLOHMANN_JSON_VERSION
ARG HARDENING_CFLAGS
ADD ".cache/downloads/haproxy/opentelemetry-cpp-${OPENTELEMETRY_CPP_VERSION}.tar.gz" /build/
ADD ".cache/downloads/haproxy/opentelemetry-proto-${OPENTELEMETRY_PROTO_VERSION}.tar.gz" /build/
ADD ".cache/downloads/haproxy/nlohmann-json-${NLOHMANN_JSON_VERSION}.tar.gz" /build/
ADD ".cache/downloads/haproxy/opentelemetry-c-wrapper-${HAPROXY_OTEL_C_WRAPPER_VERSION}.tar.gz" /build/
COPY --from=otel-abseil /opt /opt
COPY --from=otel-protobuf /opt /opt
COPY --from=otel-rapidyaml /opt /opt
ARG CURL_VERSION
ADD ".cache/downloads/haproxy/curl-${CURL_VERSION}.tar.gz" /build/
RUN cd "/build/curl-${CURL_VERSION}" && \
    ./configure --prefix=/opt --disable-shared --enable-static --with-pic \
        --with-openssl --with-zlib --without-libpsl --without-zstd --without-brotli && \
    make "-j$(nproc)" && \
    make install
RUN mv "/build/opentelemetry-c-wrapper-${HAPROXY_OTEL_C_WRAPPER_VERSION}" /build/opentelemetry-c-wrapper
RUN set -e; \
    cd "/build/opentelemetry-cpp-${OPENTELEMETRY_CPP_VERSION}"; \
    for patch_file in /build/opentelemetry-c-wrapper/scripts/build/000*-opentelemetry-cpp-*.patch; do \
        patch -p1 <"$patch_file"; \
    done
RUN PKG_CONFIG_PATH=/opt/lib/pkgconfig cmake -S "/build/opentelemetry-cpp-${OPENTELEMETRY_CPP_VERSION}" -B /build/opentelemetry-cpp-${OPENTELEMETRY_CPP_VERSION}/build \
        -DCMAKE_INSTALL_PREFIX=/opt \
        -DCMAKE_C_FLAGS="${HARDENING_CFLAGS}" \
        -DCMAKE_CXX_FLAGS="${HARDENING_CFLAGS}" \
        -DCMAKE_CXX_STANDARD=17 \
        -DCMAKE_INSTALL_LIBDIR=lib \
        -DCMAKE_BUILD_TYPE=Release \
        -DBUILD_SHARED_LIBS=OFF \
        -DOTELCPP_BUILD_PACKAGE=OFF \
        -DCMAKE_POSITION_INDEPENDENT_CODE=ON \
        -DCMAKE_POLICY_VERSION_MINIMUM=3.5 \
        -DOTELCPP_PROTO_PATH="/build/opentelemetry-proto-${OPENTELEMETRY_PROTO_VERSION}" \
        -DFETCHCONTENT_SOURCE_DIR_NLOHMANN_JSON="/build/json-${NLOHMANN_JSON_VERSION}" \
        -DOPENSSL_USE_STATIC_LIBS=TRUE \
        -DOPENSSL_ROOT_DIR=/usr \
        -DOPENSSL_SSL_LIBRARY=/usr/lib/$(gcc -dumpmachine)/libssl.a \
        -DOPENSSL_CRYPTO_LIBRARY=/usr/lib/$(gcc -dumpmachine)/libcrypto.a \
        -DCMAKE_PREFIX_PATH=/opt \
        -DCURL_LIBRARY=/opt/lib/libcurl.a \
        -DCURL_INCLUDE_DIR=/opt/include \
        -DZLIB_LIBRARY=/usr/lib/$(gcc -dumpmachine)/libz.a \
        -DZLIB_INCLUDE_DIR=/usr/include \
        -DOTELCPP_WITH_ABI_VERSION_1=OFF \
        -DOTELCPP_WITH_ABI_VERSION_2=ON \
        -DOTELCPP_WITH_CONFIGURATION=ON \
        -DOTELCPP_INSTALL=ON \
        -DOTELCPP_WITH_NO_DEPRECATED_CODE=ON \
        -DOTELCPP_WITH_OTLP_GRPC=OFF \
        -DOTELCPP_WITH_OTLP_HTTP=ON \
        -DOTELCPP_WITH_OTLP_FILE=ON \
        -DOTELCPP_WITH_OTLP_HTTP_COMPRESSION=ON \
        -DOTELCPP_WITH_ZIPKIN=ON \
        -DOTELCPP_WITH_ELASTICSEARCH=ON \
        -DOTELCPP_VERSIONED_LIBS=OFF \
        -DOTELCPP_WITH_ASYNC_EXPORT_PREVIEW=OFF \
        -DOTELCPP_WITH_THREAD_INSTRUMENTATION_PREVIEW=OFF \
        -DOTELCPP_WITH_METRICS_EXEMPLAR_PREVIEW=OFF \
        -DOTELCPP_WITH_OPENTRACING=OFF \
        -DOTELCPP_WITH_BENCHMARK=OFF \
        -DOTELCPP_WITH_EXAMPLES=OFF \
        -DOTELCPP_WITH_FUNC_TESTS=OFF \
        -DBUILD_TESTING=OFF
RUN cmake --build /build/opentelemetry-cpp-${OPENTELEMETRY_CPP_VERSION}/build --parallel "$(nproc)"
RUN cmake --install /build/opentelemetry-cpp-${OPENTELEMETRY_CPP_VERSION}/build
RUN --mount=type=cache,id=haproxy-glibc-apt-archives-${TARGETARCH},sharing=locked,target=/var/cache/apt \
    --mount=type=cache,id=haproxy-glibc-apt-lists-${TARGETARCH},sharing=locked,target=/var/lib/apt/lists \
    apt-get update && \
    apt-get install -y --no-install-recommends gawk
RUN PKG_CONFIG_PATH=/opt/lib/pkgconfig:/usr/lib/pkgconfig cmake -S /build/opentelemetry-c-wrapper -B /build/opentelemetry-c-wrapper/build \
        -DCMAKE_INSTALL_PREFIX=/opt \
        -DOPENTELEMETRY_DIR=/opt \
        -DBUILD_STATIC=ON \
        -DENABLE_THREADS=ON \
        -DWITH_RAPIDYAML=ON \
        -DWITH_LIBFYAML=OFF
RUN grep -Fx '#define USE_THREADS 1' /build/opentelemetry-c-wrapper/build/config.h
RUN cmake --build /build/opentelemetry-c-wrapper/build --parallel "$(nproc)"
RUN cmake --install /build/opentelemetry-c-wrapper/build

FROM ${GLIBC_BUILD_IMAGE} AS build
ARG TARGETARCH
ARG BUILD_TARGET=haproxy
ARG HAPROXY_VERSION
ARG HAPROXY_OTEL_ADDON_VERSION
ARG TARGET_PREFIX

RUN getconf GNU_LIBC_VERSION | grep -E '^glibc [0-9]'

WORKDIR /build
RUN --mount=type=cache,id=haproxy-glibc-apt-archives-${TARGETARCH},sharing=locked,target=/var/cache/apt \
    --mount=type=cache,id=haproxy-glibc-apt-lists-${TARGETARCH},sharing=locked,target=/var/lib/apt/lists \
    rm -f /etc/apt/apt.conf.d/docker-clean && \
    apt-get update && \
    apt-get install -y --no-install-recommends build-essential libssl-dev libpcre2-dev libzstd-dev zlib1g-dev liblua5.4-dev libcrypt-dev libcap-dev pkgconf
ADD ".cache/downloads/haproxy/haproxy-${HAPROXY_VERSION}.tar.gz" /build/
ADD ".cache/downloads/haproxy/haproxy-opentelemetry-${HAPROXY_OTEL_ADDON_VERSION}.tar.gz" /build/
COPY --from=otel-cpp /opt /opt
WORKDIR "/build/haproxy-${HAPROXY_VERSION}"
RUN PKG_CONFIG_PATH=/opt/lib/pkgconfig make "-j$(nproc)" \
    TARGET=linux-glibc \
    EXTRA_MAKE="/build/haproxy-opentelemetry-${HAPROXY_OTEL_ADDON_VERSION}" \
    USE_EPOLL=1 \
    USE_NETFILTER=1 \
    USE_PCRE2=1 \
    USE_PCRE2_JIT=1 \
    USE_POLL=1 \
    USE_THREAD=1 \
    USE_TPROXY=1 \
    USE_LINUX_TPROXY=1 \
    USE_LINUX_SPLICE=1 \
    USE_LINUX_CAP=1 \
    USE_SHM_OPEN=1 \
    USE_LIBCRYPT=1 \
    USE_CRYPT_H=1 \
    USE_GETADDRINFO=1 \
    USE_OPENSSL=1 \
    USE_KTLS=1 \
    USE_QUIC=1 \
    USE_QUIC_OPENSSL_COMPAT=1 \
    USE_ENGINE=1 \
    USE_LUA=1 \
    USE_ACCEPT4=1 \
    USE_CLOSEFROM=1 \
    USE_PRCTL=1 \
    USE_CPU_AFFINITY=1 \
    USE_TFO=1 \
    USE_NS=1 \
    USE_DL=1 \
    USE_MATH=1 \
    USE_RT=1 \
    USE_PROMEX=1 \
    USE_LIBATOMIC=1 \
    OPT_CFLAGS="-O2 -pipe -fPIE -fstack-protector-strong -fstack-clash-protection -ffunction-sections -fdata-sections -fno-delete-null-pointer-checks -fno-strict-overflow -fno-strict-aliasing -ftrivial-auto-var-init=zero -Wformat -Wformat=2 -Werror=format-security" \
    LDFLAGS="-static -static-libgcc -Wl,-z,relro -Wl,-z,now -Wl,-z,noexecstack -Wl,-z,separate-code -Wl,--as-needed -Wl,--gc-sections" \
    ADDLIB="$(PKG_CONFIG_PATH=/opt/lib/pkgconfig pkg-config --libs --static libcurl)" \
    OTEL_LDFLAGS="-Wl,--start-group $(PKG_CONFIG_PATH=/opt/lib/pkgconfig pkg-config --libs --static opentelemetry-c-wrapper opentelemetry_instrumentation_scope opentelemetry_otlp_common) -Wl,--end-group" \
    OTEL_STATIC=1 \
    OTEL_USE_VARS=1 \
    SSL_LIB="/usr/lib/$(gcc -dumpmachine)" \
    SSL_INC=/usr/include/openssl \
    LUA_LIB="/usr/lib/$(gcc -dumpmachine)" \
    LUA_INC=/usr/include/lua5.4
RUN make install \
    PREFIX=${TARGET_PREFIX}

FROM ${UBI10_VERIFY_IMAGE} AS verify
SHELL ["/bin/bash", "-eo", "pipefail", "-c"]
ARG GLIBC_MAX_LINUX_ABI
ARG TARGETARCH
ARG BUILD_TARGET=haproxy
ARG TARGET_PREFIX
RUN --mount=type=cache,id=haproxy-glibc-dnf-${TARGETARCH},sharing=locked,target=/var/cache/dnf \
    microdnf -y install file binutils strace
COPY --from=build ${TARGET_PREFIX} ${TARGET_PREFIX}
RUN test -x "${TARGET_PREFIX}/sbin/haproxy"
RUN file -b "${TARGET_PREFIX}/sbin/haproxy" | grep '^ELF '
RUN abi=$(LC_ALL=C readelf -nW "${TARGET_PREFIX}/sbin/haproxy" | sed -n 's/.*OS: Linux, ABI: \([0-9.]*\).*/\1/p') && \
    test -n "$abi" && \
    echo "Linux ABI: $abi (maximum ${GLIBC_MAX_LINUX_ABI})" && \
    { echo "$abi"; echo "$GLIBC_MAX_LINUX_ABI"; } | sort -V -C
RUN readelf -l "${TARGET_PREFIX}/sbin/haproxy" | ( ! grep INTERP )
RUN readelf -d "${TARGET_PREFIX}/sbin/haproxy" | ( ! grep '(NEEDED)' )
RUN timeout --kill-after=5s 30s strace "${TARGET_PREFIX}/sbin/haproxy" -vv
RUN printf '%s\n' 'global' '    nbthread 2' 'frontend check' '    bind 127.0.0.1:8080' '    timeout client 5s' > /tmp/threads.cfg && \
    timeout --kill-after=5s 30s "${TARGET_PREFIX}/sbin/haproxy" -c -f /tmp/threads.cfg

FROM ${CENTOS_VERIFY_IMAGE} AS verify-centos
SHELL ["/bin/bash", "-eo", "pipefail", "-c"]
ARG TARGETARCH
ARG CENTOS_VERIFY_IMAGE
ARG HAPROXY_OTEL_C_WRAPPER_VERSION
ARG TARGET_PREFIX
RUN sed -ri '/^\[base\]/,/^\[/s/^mirrorlist=/#mirrorlist=/' /etc/yum.repos.d/CentOS-Base.repo
RUN sed -ri '/^\[base\]/,/^\[/s|^#?baseurl=https?://mirror\.centos\.org/(centos/)?(altarch/)?\$releasever/|baseurl=https://vault.centos.org/\2'"${CENTOS_VERIFY_IMAGE##*:}"'/|' /etc/yum.repos.d/CentOS-Base.repo
RUN --mount=type=cache,id=haproxy-glibc-yum-${TARGETARCH},sharing=locked,target=/var/cache/yum \
    yum -y --disablerepo='*' --enablerepo=base --setopt=base.gpgcheck=1 install file binutils strace
COPY --from=verify ${TARGET_PREFIX} ${TARGET_PREFIX}
RUN test -x "${TARGET_PREFIX}/sbin/haproxy"
RUN file -b "${TARGET_PREFIX}/sbin/haproxy" | grep '^ELF '
RUN LC_ALL=C readelf -h "${TARGET_PREFIX}/sbin/haproxy" | grep -E '^[[:space:]]*Type:[[:space:]]+(EXEC|DYN)([[:space:]]|$)'
RUN readelf -l "${TARGET_PREFIX}/sbin/haproxy" | ( ! grep INTERP )
RUN readelf -d "${TARGET_PREFIX}/sbin/haproxy" | ( ! grep '(NEEDED)' )
RUN features=$(timeout --kill-after=5s 30s strace "${TARGET_PREFIX}/sbin/haproxy" -vv) && \
    printf '%s\n' "$features" && \
    printf '%s\n' "$features" | grep -Fq "C Wrapper version ${HAPROXY_OTEL_C_WRAPPER_VERSION}-" && \
    printf '%s\n' "$features" | grep -Eq '^Feature list :.*[[:space:]]\+THREAD([[:space:]]|$)' && \
    printf '%s\n' "$features" | grep -Eq '^Feature list :.*[[:space:]]\+CLOSEFROM([[:space:]]|$)'

FROM scratch

ARG TARGET_PREFIX

COPY --from=verify-centos ${TARGET_PREFIX} .
EXPOSE 80 443
ENTRYPOINT ["./sbin/haproxy"]
