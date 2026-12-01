FROM golang:1.27 AS build

WORKDIR /src

# Module graph first: this layer stays cached until go.mod/go.sum change.
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/recorder ./cmd/recorder

FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=build /out/recorder /recorder

# MCP + health on 8080/tcp; one UDP port per leg in 47000-47199.
EXPOSE 8080/tcp
EXPOSE 47000-47199/udp

ENTRYPOINT ["/recorder"]
