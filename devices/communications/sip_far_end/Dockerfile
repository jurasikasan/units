FROM golang:1.27.3 AS builder
WORKDIR /src
COPY go.mod go.sum ./
COPY cmd/ ./cmd/
COPY internal/ ./internal/
RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -o far_end ./cmd/far_end

# SIPp (GPL-2.0) is Ubuntu's sip-tester package, run as a program of its own;
# none of its code is in this unit.
FROM ubuntu:24.04
RUN apt-get update \
 && apt-get install -y --no-install-recommends sip-tester \
 && rm -rf /var/lib/apt/lists/*
COPY --from=builder /src/far_end /usr/local/bin/far_end
EXPOSE 5060/udp 6000/udp
CMD ["far_end", "serve"]
