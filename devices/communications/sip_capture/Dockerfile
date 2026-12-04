FROM golang:1.27.3 AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -o capture ./cmd/capture

# Runs in a phone's network namespace (network_mode: service:<phone>) with
# CAP_NET_RAW; its own port is only health.
FROM alpine:3.20
COPY --from=builder /src/capture /usr/local/bin/capture
CMD ["capture"]
