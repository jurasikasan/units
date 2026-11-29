FROM golang:1.27.3 AS build

WORKDIR /src

# Module graph first: this layer stays cached until go.mod/go.sum change.
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/space ./cmd/space

FROM alpine:3.22

RUN adduser -D -H -u 65532 space

COPY --from=build /out/space /space

USER 65532

# The API and /health on 8080; it reaches the bodies' hosts, its Postgres and Redis.
EXPOSE 8080/tcp

ENTRYPOINT ["/space"]
