# syntax=docker/dockerfile:1
ARG CENTOS_7_IMAGE
ARG UBI_9_IMAGE
ARG DEBIAN_9_IMAGE
ARG DEBIAN_11_IMAGE
ARG DEBIAN_13_IMAGE
ARG ALPINE_323_IMAGE
ARG ALPINE_324_IMAGE

FROM ${CENTOS_7_IMAGE} AS centos-7
COPY --from=runtime-artifact /bin/apache-exporter /apache-exporter
RUN --network=none /apache-exporter --version && touch /verified

FROM ${UBI_9_IMAGE} AS ubi-9
COPY --from=runtime-artifact /bin/apache-exporter /apache-exporter
RUN --network=none /apache-exporter --version && touch /verified

FROM ${DEBIAN_9_IMAGE} AS debian-9
COPY --from=runtime-artifact /bin/apache-exporter /apache-exporter
RUN --network=none /apache-exporter --version && touch /verified

FROM ${DEBIAN_11_IMAGE} AS debian-11
COPY --from=runtime-artifact /bin/apache-exporter /apache-exporter
RUN --network=none /apache-exporter --version && touch /verified

FROM ${DEBIAN_13_IMAGE} AS debian-13
COPY --from=runtime-artifact /bin/apache-exporter /apache-exporter
RUN --network=none /apache-exporter --version && touch /verified

FROM ${ALPINE_323_IMAGE} AS alpine-3-23
COPY --from=runtime-artifact /bin/apache-exporter /apache-exporter
RUN --network=none /apache-exporter --version && touch /verified

FROM ${ALPINE_324_IMAGE} AS alpine-3-24
COPY --from=runtime-artifact /bin/apache-exporter /apache-exporter
RUN --network=none /apache-exporter --version && touch /verified

FROM scratch AS verify-runtime-matrix
COPY --from=centos-7 /verified /centos-7
COPY --from=ubi-9 /verified /ubi-9
COPY --from=debian-9 /verified /debian-9
COPY --from=debian-11 /verified /debian-11
COPY --from=debian-13 /verified /debian-13
COPY --from=alpine-3-23 /verified /alpine-3-23
COPY --from=alpine-3-24 /verified /alpine-3-24
