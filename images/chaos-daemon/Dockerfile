# syntax=docker/dockerfile:1

FROM curlimages/curl:8.24.0 AS binaryimage

USER root

ARG HTTPS_PROXY
ARG HTTP_PROXY

ENV http_proxy=$HTTP_PROXY
ENV https_proxy=$HTTPS_PROXY

ARG TARGET_PLATFORM=amd64

RUN mkdir -p /tmp/bin && \
    curl -L https://mirrors.chaos-mesh.org/byteman-chaos-mesh-download-v4.0.27-0.12.tar.gz -o /usr/local/byteman.tar.gz && \
    tar xvf /usr/local/byteman.tar.gz -C /usr/local && \
    mv /usr/local/byteman-chaos-mesh-download-v4.0.27-0.12 /tmp/byteman && \
    rm /usr/local/byteman.tar.gz

RUN curl -L "https://github.com/chaos-mesh/toda/releases/download/v0.5.1/toda-linux-${TARGET_PLATFORM}.tar.gz" | tar xz -C /tmp/bin
RUN case "$TARGET_PLATFORM" in \
    'amd64') \
    export NSEXEC_ARCH='x86_64'; \
    ;; \
    'arm64') \
    export NSEXEC_ARCH='aarch64'; \
    ;; \
    *) echo >&2 "error: unsupported architecture '$TARGET_PLATFORM'"; exit 1 ;; \
    esac; \
    curl -L https://github.com/chaos-mesh/nsexec/releases/download/v0.1.7-r1/nsexec-$NSEXEC_ARCH-unknown-linux-gnu.tar.gz | tar xz -C /tmp/bin; \
    curl -L https://github.com/chaos-mesh/chaos-tproxy/releases/download/v0.7.0/tproxy-$NSEXEC_ARCH.tar.gz | tar xz -C /tmp/bin; \
    curl -L https://github.com/chaos-mesh/memStress/releases/download/v0.4.0/memStress_v0.4.0-$NSEXEC_ARCH-linux-gnu.tar.gz | tar xz -C /tmp/bin

# ---
# Build stress-ng from Debian Trixie source without Mesa/EGL/LLVM GPU dependencies
# (Debian's prebuilt stress-ng pulls ~230MB of libllvm19/mesa-libgallium/libz3-4/libxml2).
FROM debian:trixie-slim AS stress-ng-builder

ENV DEBIAN_FRONTEND=noninteractive

ARG HTTPS_PROXY
ARG HTTP_PROXY

ENV http_proxy=$HTTP_PROXY
ENV https_proxy=$HTTPS_PROXY

RUN sed -i 's/^Types: deb$/Types: deb deb-src/' /etc/apt/sources.list.d/debian.sources && \
    apt-get -o Acquire::Retries=3 update --allow-releaseinfo-change && \
    apt-get -o Acquire::Retries=3 install -y --no-install-recommends \
        dpkg-dev gcc make libc6-dev \
        libacl1-dev libbsd-dev libcap-dev libgmp-dev \
        libjpeg62-turbo-dev libjudy-dev libkeyutils-dev libkmod-dev \
        libmpfr-dev libsctp-dev libxxhash-dev zlib1g-dev && \
    mkdir -p /tmp/stress-ng && \
    cd /tmp/stress-ng && \
    apt-get -o Acquire::Retries=3 source stress-ng && \
    cd stress-ng-* && \
    make -j"$(nproc)" && \
    install -s -m 0755 stress-ng /usr/local/bin/stress-ng && \
    rm -rf /tmp/stress-ng /var/lib/apt/lists/*

# ---
FROM debian:trixie-slim

ENV DEBIAN_FRONTEND=noninteractive

ARG HTTPS_PROXY
ARG HTTP_PROXY

ENV http_proxy=$HTTP_PROXY
ENV https_proxy=$HTTPS_PROXY

RUN apt-get -o Acquire::Retries=3 update --allow-releaseinfo-change && \
    apt-get -o Acquire::Retries=3 upgrade -y && \
    apt-get -o Acquire::Retries=3 install -y --no-install-recommends \
        tzdata iptables ebtables nftables kmod net-tools ipset iproute2 fuse util-linux procps openjdk-21-jre-headless \
        libacl1 libbsd0 libgmp10 libjpeg62-turbo libjudydebian1 libmpfr6 libsctp1 libxxhash0 zlib1g && \
    rm -rf /var/lib/apt/lists/*

ENV RUST_BACKTRACE=1
ENV BYTEMAN_HOME=/usr/local/byteman
ENV PATH=$PATH:/usr/local/byteman/bin
RUN ln -s /usr/lib/jvm/java-21-openjdk-$(dpkg --print-architecture) /usr/local/java
ENV JAVA_HOME=/usr/local/java
ENV PATH=$PATH:/usr/local/bin

COPY bin/chaos-daemon /usr/local/bin/chaos-daemon
COPY bin/pause /usr/local/bin/pause
COPY bin/cdh /usr/local/bin/cdh
COPY --from=stress-ng-builder /usr/local/bin/stress-ng /usr/local/bin/stress-ng
COPY --from=binaryimage /tmp/byteman /usr/local/byteman
COPY --from=binaryimage /tmp/bin/* /usr/local/bin/

RUN mv /usr/local/bin/libnsenter.so /usr/local/lib/libnsenter.so
