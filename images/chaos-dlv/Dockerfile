# syntax=docker/dockerfile:1

FROM golang:1.27.5-alpine3.25 AS build-env
RUN go install github.com/go-delve/delve/cmd/dlv@v1.27.2

FROM alpine:3.25

RUN apk upgrade --no-cache && apk add --no-cache procps

COPY --from=build-env /go/bin/dlv /
CMD ["sh", "-c", "/dlv attach $(ps axf | grep $CMD_NAME | grep -v grep | awk '{print $1}') --listen=:8000 --headless=true --api-version=2 --accept-multiclient --continue"]
