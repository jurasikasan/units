FROM golang:1.27 AS build

WORKDIR /src

COPY go.mod ./
COPY . .
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /out/cache ./cmd/cache

FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=build /out/cache /cache

# Entries on a volume here when CACHE_DIR=/data; owned by nonroot.
COPY --from=build --chown=65532:65532 /tmp /data

# OpenAI's speech door and health, 8080/tcp.
EXPOSE 8080/tcp

ENTRYPOINT ["/cache"]
