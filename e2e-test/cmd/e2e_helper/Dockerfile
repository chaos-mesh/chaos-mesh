# syntax=docker/dockerfile:1

FROM golang:1.27.5-alpine3.25

WORKDIR /src

COPY . /src

RUN go build -o test .

FROM alpine:3.25

COPY --from=0 /src/test /bin

ENTRYPOINT ["/bin/test"]
