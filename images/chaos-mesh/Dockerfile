# syntax=docker/dockerfile:1

FROM alpine:3.24

ARG HTTPS_PROXY
ARG HTTP_PROXY

RUN apk upgrade --no-cache && apk add --no-cache tzdata

COPY bin/chaos-controller-manager /usr/local/bin/chaos-controller-manager
