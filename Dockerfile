# Compile once; the runner image keeps Go so workspace can build client suites
# at each SHA with `go test -c`.
FROM golang:1.27.5-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /out/gokata ./cmd/gokata \
 && CGO_ENABLED=0 go build -trimpath -o /out/gokata-web ./cmd/gokata-web

FROM alpine:3.21 AS web
RUN apk add --no-cache ca-certificates && adduser -D -u 10001 gokata
COPY --from=build --chown=gokata:gokata /out/gokata-web /usr/local/bin/gokata-web
USER gokata
EXPOSE 8081
ENTRYPOINT ["gokata-web"]
CMD ["--addr", ":8081", "--api", "http://gokata:8080"]

FROM golang:1.27.5-alpine AS gokata
RUN apk add --no-cache git ca-certificates openssh-client \
 && adduser -D -u 10001 gokata \
 && mkdir -p /suite /var/lib/gokata \
 && chown -R gokata:gokata /suite /var/lib/gokata \
 && git config --system --add safe.directory /suite
COPY --from=build --chown=gokata:gokata /out/gokata /usr/local/bin/gokata
ENV HOME=/var/lib/gokata \
    GOPATH=/var/lib/gokata/go \
    GOCACHE=/var/lib/gokata/go-cache \
    GOMODCACHE=/var/lib/gokata/go/pkg/mod
WORKDIR /suite
USER gokata
EXPOSE 8080
ENTRYPOINT ["gokata"]
CMD ["serve", "--addr", ":8080", "--scenarios", "scenarios", "--steps", "tests/steps", \
     "--store", "/var/lib/gokata/reports", "--workspace", "/var/lib/gokata/workspace", \
     "--repo", "/suite"]
