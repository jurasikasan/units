FROM golang:1.27.3 AS build

WORKDIR /src

# Module graph first: this layer stays cached until go.mod/go.sum change.
COPY go.mod go.sum ./
RUN go mod download

COPY . .
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /out/recollection ./cmd/recollection

FROM alpine:3.22

RUN adduser -D -H -u 65532 recollection

COPY --from=build /out/recollection /recollection

USER 65532

# MCP and GET /health on 8080; what is perceived arrives by Redis.
EXPOSE 8080/tcp

ENTRYPOINT ["/recollection"]
