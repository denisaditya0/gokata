# Multi-stage build: compile once, then run on a Go image because the workspace
# builds the suite binary at each SHA with `go test -c`.
FROM golang:1.27.5-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /out/gokata ./cmd/gokata

FROM golang:1.27.5-alpine
RUN apk add --no-cache git ca-certificates openssh-client \
 && adduser -D -u 10001 gokata
COPY --from=build --chown=gokata:gokata /out/gokata /usr/local/bin/gokata
WORKDIR /suite
RUN chown gokata:gokata /suite
USER gokata
EXPOSE 8080
ENTRYPOINT ["gokata", "serve"]
CMD ["--addr", ":8080", "--scenarios", "scenarios", "--steps", "tests/steps", "--store", "reports"]
