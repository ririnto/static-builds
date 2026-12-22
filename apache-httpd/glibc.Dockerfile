ARG GLIBC_BUILD_IMAGE
ARG UBI10_VERIFY_IMAGE
ARG CENTOS_VERIFY_IMAGE
ARG ALPINE_VERIFY_IMAGE
ARG TARGET_PREFIX=/home/nobody

FROM ${GLIBC_BUILD_IMAGE} AS build
ARG TARGETARCH
ARG BUILD_TARGET=apache-httpd
ARG HTTPD_VERSION
ARG APR_VERSION
ARG APR_UTIL_VERSION
ARG TARGET_PREFIX

RUN getconf GNU_LIBC_VERSION | grep -E '^glibc [0-9]'

WORKDIR /build
RUN --mount=type=cache,id=apache-httpd-glibc-apt-archives-${TARGETARCH},sharing=locked,target=/var/cache/apt \
    --mount=type=cache,id=apache-httpd-glibc-apt-lists-${TARGETARCH},sharing=locked,target=/var/lib/apt/lists \
    rm -f /etc/apt/apt.conf.d/docker-clean && \
    apt-get update && \
    apt-get install -y --no-install-recommends build-essential perl libssl-dev libnghttp2-dev libpcre2-dev zlib1g-dev libexpat1-dev libbrotli-dev libzstd-dev
ADD ".cache/downloads/apache-httpd/httpd-${HTTPD_VERSION}.tar.gz" /build/
ADD ".cache/downloads/apache-httpd/apr-${APR_VERSION}.tar.gz" /build/
ADD ".cache/downloads/apache-httpd/apr-util-${APR_UTIL_VERSION}.tar.gz" /build/
RUN mv "/build/apr-${APR_VERSION}" "/build/httpd-${HTTPD_VERSION}/srclib/apr"
RUN mv "/build/apr-util-${APR_UTIL_VERSION}" "/build/httpd-${HTTPD_VERSION}/srclib/apr-util"
WORKDIR "/build/httpd-${HTTPD_VERSION}"
RUN sed -i '/^ *ap_openssl_libs=.*apr_config --libs/s/"$/ -l:libz.a -l:libzstd.a"/' configure
RUN ./configure \
    --prefix=${TARGET_PREFIX} \
    --disable-shared \
    --enable-static \
    --enable-pie \
    --enable-mods-static=few \
    --enable-socache-shmcb \
    --enable-so=no \
    --enable-watchdog \
    --enable-deflate \
    --enable-brotli \
    --enable-http \
    --enable-remoteip \
    --enable-logio \
    --enable-expires \
    --enable-ratelimit \
    --enable-proxy \
    --enable-proxy-http \
    --enable-proxy-balancer \
    --enable-proxy-hcheck \
    --enable-slotmem-shm \
    --enable-ssl \
    --enable-ssl-staticlib-deps \
    --enable-static-rotatelogs \
    --enable-http2 \
    --enable-nghttp2-staticlib-deps \
    --enable-proxy-http2 \
    --enable-lbmethod-byrequests \
    --enable-lbmethod-bytraffic \
    --enable-lbmethod-bybusyness \
    --disable-autoindex \
    --enable-asis \
    --enable-rewrite \
    --disable-proxy-ajp \
    --disable-proxy-connect \
    --disable-proxy-express \
    --disable-proxy-fcgi \
    --disable-proxy-fdpass \
    --disable-proxy-ftp \
    --disable-proxy-scgi \
    --disable-proxy-uwsgi \
    --disable-lbmethod-heartbeat \
    --with-included-apr \
    --with-mpm=event \
    CFLAGS="-O2 -pipe -fPIE -fstack-protector-strong -fstack-clash-protection -ffunction-sections -fdata-sections -fno-delete-null-pointer-checks -fno-strict-overflow -fno-strict-aliasing -ftrivial-auto-var-init=zero -Wformat -Wformat=2 -Werror=format-security" \
    LDFLAGS="-static-pie -static-libgcc -Wl,-z,relro -Wl,-z,now -Wl,-z,noexecstack -Wl,-z,separate-code -Wl,--as-needed -Wl,--gc-sections" \
    LIBS="-lbrotlienc -lbrotlidec -lbrotlicommon -l:libm.a"
RUN make "-j$(nproc)"
RUN make install

FROM ${UBI10_VERIFY_IMAGE} AS verify
SHELL ["/bin/bash", "-eo", "pipefail", "-c"]
ARG GLIBC_MAX_LINUX_ABI
ARG TARGETARCH
ARG BUILD_TARGET=apache-httpd
ARG TARGET_PREFIX
RUN --mount=type=cache,id=apache-httpd-glibc-dnf-${TARGETARCH},sharing=locked,target=/var/cache/dnf \
    microdnf -y install file binutils strace
COPY --from=build ${TARGET_PREFIX} ${TARGET_PREFIX}
RUN test -x "${TARGET_PREFIX}/bin/httpd"
RUN test -x "${TARGET_PREFIX}/bin/rotatelogs"
RUN file -b "${TARGET_PREFIX}/bin/httpd" | grep '^ELF '
RUN abi=$(LC_ALL=C readelf -nW "${TARGET_PREFIX}/bin/httpd" | sed -n 's/.*OS: Linux, ABI: \([0-9.]*\).*/\1/p') && \
    test -n "$abi" && \
    echo "Linux ABI: $abi (maximum ${GLIBC_MAX_LINUX_ABI})" && \
    { echo "$abi"; echo "$GLIBC_MAX_LINUX_ABI"; } | sort -V -C
RUN readelf -l "${TARGET_PREFIX}/bin/httpd" | ( ! grep INTERP )
RUN readelf -d "${TARGET_PREFIX}/bin/httpd" | ( ! grep '(NEEDED)' )
RUN LC_ALL=C readelf -h "${TARGET_PREFIX}/bin/rotatelogs" | grep -E '^[[:space:]]*Type:[[:space:]]+(EXEC|DYN)([[:space:]]|$)'
RUN abi=$(LC_ALL=C readelf -nW "${TARGET_PREFIX}/bin/rotatelogs" | sed -n 's/.*OS: Linux, ABI: \([0-9.]*\).*/\1/p') && \
    test -n "$abi" && \
    echo "Linux ABI: $abi (maximum ${GLIBC_MAX_LINUX_ABI})" && \
    { echo "$abi"; echo "$GLIBC_MAX_LINUX_ABI"; } | sort -V -C
RUN readelf -l "${TARGET_PREFIX}/bin/rotatelogs" | ( ! grep INTERP )
RUN readelf -d "${TARGET_PREFIX}/bin/rotatelogs" | ( ! grep '(NEEDED)' )
RUN timeout --kill-after=5s 30s strace "${TARGET_PREFIX}/bin/httpd" -V
RUN "${TARGET_PREFIX}/bin/httpd" -l
RUN "${TARGET_PREFIX}/bin/httpd" -M
RUN echo "daemon:x:2:" > /etc/group
RUN echo "daemon:x:2:2:daemon:/home/nobody:/sbin/nologin" > /etc/passwd

FROM ${CENTOS_VERIFY_IMAGE} AS verify-centos
SHELL ["/bin/bash", "-eo", "pipefail", "-c"]
ARG TARGETARCH
ARG CENTOS_VERIFY_IMAGE
ARG TARGET_PREFIX
RUN sed -ri '/^\[base\]/,/^\[/s/^mirrorlist=/#mirrorlist=/' /etc/yum.repos.d/CentOS-Base.repo
RUN sed -ri '/^\[base\]/,/^\[/s|^#?baseurl=https?://mirror\.centos\.org/(centos/)?(altarch/)?\$releasever/|baseurl=https://vault.centos.org/\2'"${CENTOS_VERIFY_IMAGE##*:}"'/|' /etc/yum.repos.d/CentOS-Base.repo
RUN --mount=type=cache,id=apache-httpd-glibc-yum-${TARGETARCH},sharing=locked,target=/var/cache/yum \
    yum -y --disablerepo='*' --enablerepo=base --setopt=base.gpgcheck=1 install file binutils strace
COPY --from=verify ${TARGET_PREFIX} ${TARGET_PREFIX}
RUN test -x "${TARGET_PREFIX}/bin/httpd"
RUN test -x "${TARGET_PREFIX}/bin/rotatelogs"
RUN file -b "${TARGET_PREFIX}/bin/httpd" | grep '^ELF '
RUN LC_ALL=C readelf -h "${TARGET_PREFIX}/bin/httpd" | grep -E '^[[:space:]]*Type:[[:space:]]+(EXEC|DYN)([[:space:]]|$)'
RUN readelf -l "${TARGET_PREFIX}/bin/httpd" | ( ! grep INTERP )
RUN readelf -d "${TARGET_PREFIX}/bin/httpd" | ( ! grep '(NEEDED)' )
RUN LC_ALL=C readelf -h "${TARGET_PREFIX}/bin/rotatelogs" | grep -E '^[[:space:]]*Type:[[:space:]]+(EXEC|DYN)([[:space:]]|$)'
RUN readelf -l "${TARGET_PREFIX}/bin/rotatelogs" | ( ! grep INTERP )
RUN readelf -d "${TARGET_PREFIX}/bin/rotatelogs" | ( ! grep '(NEEDED)' )
RUN timeout --kill-after=5s 30s strace "${TARGET_PREFIX}/bin/httpd" -V
RUN "${TARGET_PREFIX}/bin/httpd" -l
RUN "${TARGET_PREFIX}/bin/httpd" -M

FROM ${ALPINE_VERIFY_IMAGE} AS verify-alpine
ARG TARGETARCH
ARG TARGET_PREFIX
RUN --mount=type=cache,id=apache-httpd-glibc-apk-${TARGETARCH},sharing=locked,target=/var/cache/apk \
    apk add coreutils strace
COPY --from=verify-centos ${TARGET_PREFIX} ${TARGET_PREFIX}
RUN --network=none timeout --kill-after=5s 30s strace -e trace=execve "${TARGET_PREFIX}/bin/httpd" -V

FROM scratch

ARG TARGET_PREFIX

COPY --from=verify-alpine ${TARGET_PREFIX} .
COPY --from=verify /etc/passwd /etc/group /etc/
EXPOSE 80 443
ENTRYPOINT ["./bin/httpd"]
CMD ["-D", "FOREGROUND"]
