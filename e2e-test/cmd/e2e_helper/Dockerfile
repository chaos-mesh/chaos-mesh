# syntax=docker/dockerfile:1

FROM golang:1.27.3-alpine3.24

WORKDIR /src

COPY . /src

RUN go build -o test .

FROM alpine:3.24

COPY --from=0 /src/test /bin

ENTRYPOINT ["/bin/test"]
