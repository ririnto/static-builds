ARG GLIBC_BUILD_IMAGE
ARG UBI10_VERIFY_IMAGE
ARG CENTOS_VERIFY_IMAGE
ARG ALPINE_VERIFY_IMAGE
ARG TARGET_PREFIX=/home/nobody

FROM ${GLIBC_BUILD_IMAGE} AS build
ARG TARGETARCH
ARG BUILD_TARGET=nginx-upstream-healthcheck
ARG NGINX_VERSION
ARG NGINX_VTS_MODULE_VERSION
ARG NJS_VERSION
ARG QUICKJS_VERSION
ARG TARGET_PREFIX

RUN getconf GNU_LIBC_VERSION | grep -E '^glibc [0-9]'

WORKDIR /build
RUN --mount=type=cache,id=nginx-upstream-healthcheck-glibc-apt-archives-${TARGETARCH},sharing=locked,target=/var/cache/apt \
    --mount=type=cache,id=nginx-upstream-healthcheck-glibc-apt-lists-${TARGETARCH},sharing=locked,target=/var/lib/apt/lists \
    rm -f /etc/apt/apt.conf.d/docker-clean && \
    apt-get update && \
    apt-get install -y --no-install-recommends build-essential cmake pkgconf libatomic-ops-dev libssl-dev libzstd-dev libpcre2-dev zlib1g-dev
ADD ".cache/downloads/nginx-upstream-healthcheck/nginx-${NGINX_VERSION}.tar.gz" /build/
ADD ".cache/downloads/nginx-upstream-healthcheck/nginx-module-vts-${NGINX_VTS_MODULE_VERSION}.tar.gz" "/build/nginx-${NGINX_VERSION}/"
ADD ".cache/downloads/nginx-upstream-healthcheck/njs-${NJS_VERSION}.tar.gz" /build/
ADD ".cache/downloads/nginx-upstream-healthcheck/quickjs-${QUICKJS_VERSION}.tar.gz" /build/
RUN cmake -S "/build/quickjs-${QUICKJS_VERSION}" -B /build/quickjs-build \
    -DBUILD_SHARED_LIBS=OFF -DCMAKE_POSITION_INDEPENDENT_CODE=ON -DCMAKE_BUILD_TYPE=Release
RUN cmake --build /build/quickjs-build "-j$(nproc)"
RUN cmake --install /build/quickjs-build
ENV NJS_QUICKJS=YES
ENV NJS_LIBXSLT=NO
COPY nginx-upstream-healthcheck/ngx_http_upstream_healthcheck_module "/build/nginx-${NGINX_VERSION}/ngx_http_upstream_healthcheck_module"
WORKDIR "/build/nginx-${NGINX_VERSION}"
RUN sed -i 's/-lssl -lcrypto $NGX_LIBDL/$(pkg-config --static --libs openssl) $NGX_LIBDL/' auto/lib/openssl/conf
RUN ./configure \
  --prefix="${TARGET_PREFIX}" \
  --conf-path=config/nginx.conf \
  --with-threads \
  --with-file-aio \
  --with-http_ssl_module \
  --with-http_v2_module \
  --with-http_v3_module \
  --with-http_realip_module \
  --with-http_auth_request_module \
  --with-http_gunzip_module \
  --with-http_gzip_static_module \
  --with-http_slice_module \
  --with-http_stub_status_module \
  --without-http_ssi_module \
  --without-http_userid_module \
  --without-http_autoindex_module \
  --without-http_fastcgi_module \
  --without-http_uwsgi_module \
  --without-http_scgi_module \
  --without-http_memcached_module \
  --without-http_empty_gif_module \
  --without-http_browser_module \
  --with-stream \
  --with-stream_ssl_module \
  --with-stream_realip_module \
  --with-stream_ssl_preread_module \
  "--add-module=nginx-module-vts-${NGINX_VTS_MODULE_VERSION}" \
  "--add-module=ngx_http_upstream_healthcheck_module" \
  "--add-module=/build/njs-${NJS_VERSION}/nginx" \
  --with-cc-opt="-O2 -pipe -fPIE -fstack-protector-strong -fstack-clash-protection -ffunction-sections -fdata-sections -fno-delete-null-pointer-checks -fno-strict-overflow -fno-strict-aliasing -ftrivial-auto-var-init=zero -Wformat -Wformat=2 -Werror=format-security" \
  --with-ld-opt="-L/usr/local/lib -static -static-libgcc -Wl,-z,relro -Wl,-z,now -Wl,-z,noexecstack -Wl,-z,separate-code -Wl,--as-needed" \
  --with-libatomic
RUN make "-j$(nproc)"
RUN make install
RUN mkdir -p "${TARGET_PREFIX}/config/conf.d"
COPY nginx-upstream-healthcheck/config/nginx.conf ${TARGET_PREFIX}/config/nginx.conf

FROM ${UBI10_VERIFY_IMAGE} AS verify
SHELL ["/bin/bash", "-eo", "pipefail", "-c"]
ARG GLIBC_MAX_LINUX_ABI
ARG TARGETARCH
ARG BUILD_TARGET=nginx-upstream-healthcheck
ARG TARGET_PREFIX
RUN --mount=type=cache,id=nginx-upstream-healthcheck-glibc-dnf-${TARGETARCH},sharing=locked,target=/var/cache/dnf \
    microdnf -y install file binutils strace
COPY --from=build ${TARGET_PREFIX} ${TARGET_PREFIX}
RUN test -x "${TARGET_PREFIX}/sbin/nginx"
RUN file -b "${TARGET_PREFIX}/sbin/nginx" | grep '^ELF '
RUN abi=$(LC_ALL=C readelf -nW "${TARGET_PREFIX}/sbin/nginx" | sed -n 's/.*OS: Linux, ABI: \([0-9.]*\).*/\1/p') && \
    test -n "$abi" && \
    echo "Linux ABI: $abi (maximum ${GLIBC_MAX_LINUX_ABI})" && \
    { echo "$abi"; echo "$GLIBC_MAX_LINUX_ABI"; } | sort -V -C
RUN readelf -l "${TARGET_PREFIX}/sbin/nginx" | ( ! grep INTERP )
RUN readelf -d "${TARGET_PREFIX}/sbin/nginx" | ( ! grep '(NEEDED)' )
RUN timeout --kill-after=5s 30s strace "${TARGET_PREFIX}/sbin/nginx" -V
RUN echo "nobody:x:65534:" > /etc/group
RUN echo "nobody:x:65534:65534:nobody:/home/nobody:/sbin/nologin" > /etc/passwd

FROM ${CENTOS_VERIFY_IMAGE} AS verify-centos
SHELL ["/bin/bash", "-eo", "pipefail", "-c"]
ARG TARGETARCH
ARG CENTOS_VERIFY_IMAGE
ARG TARGET_PREFIX
RUN sed -ri '/^\[base\]/,/^\[/s/^mirrorlist=/#mirrorlist=/' /etc/yum.repos.d/CentOS-Base.repo
RUN sed -ri '/^\[base\]/,/^\[/s|^#?baseurl=https?://mirror\.centos\.org/(centos/)?(altarch/)?\$releasever/|baseurl=https://vault.centos.org/\2'"${CENTOS_VERIFY_IMAGE##*:}"'/|' /etc/yum.repos.d/CentOS-Base.repo
RUN --mount=type=cache,id=nginx-upstream-healthcheck-glibc-yum-${TARGETARCH},sharing=locked,target=/var/cache/yum \
    yum -y --disablerepo='*' --enablerepo=base --setopt=base.gpgcheck=1 install file binutils strace
COPY --from=verify ${TARGET_PREFIX} ${TARGET_PREFIX}
RUN test -x "${TARGET_PREFIX}/sbin/nginx"
RUN file -b "${TARGET_PREFIX}/sbin/nginx" | grep '^ELF '
RUN LC_ALL=C readelf -h "${TARGET_PREFIX}/sbin/nginx" | grep -E '^[[:space:]]*Type:[[:space:]]+(EXEC|DYN)([[:space:]]|$)'
RUN readelf -l "${TARGET_PREFIX}/sbin/nginx" | ( ! grep INTERP )
RUN readelf -d "${TARGET_PREFIX}/sbin/nginx" | ( ! grep '(NEEDED)' )
RUN timeout --kill-after=5s 30s strace "${TARGET_PREFIX}/sbin/nginx" -V

FROM ${ALPINE_VERIFY_IMAGE} AS verify-alpine
ARG TARGETARCH
ARG TARGET_PREFIX
RUN --mount=type=cache,id=nginx-upstream-healthcheck-glibc-apk-${TARGETARCH},sharing=locked,target=/var/cache/apk \
    apk add coreutils strace
COPY --from=verify-centos ${TARGET_PREFIX} ${TARGET_PREFIX}
RUN --network=none timeout --kill-after=5s 30s strace -e trace=execve "${TARGET_PREFIX}/sbin/nginx" -V

FROM scratch

ARG TARGET_PREFIX

COPY --from=verify-alpine ${TARGET_PREFIX} /
COPY --from=verify /etc/passwd /etc/group /etc/
EXPOSE 80 443
ENTRYPOINT ["/sbin/nginx", "-p", "/", "-g", "daemon off;"]
