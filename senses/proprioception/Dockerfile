FROM golang:1.27 AS build

WORKDIR /src

# Module graph first: this layer stays cached until go.mod/go.sum change.
COPY go.mod go.sum ./
RUN go mod download

COPY . .
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /out/proprioception ./cmd/proprioception

FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=build /out/proprioception /proprioception

# MCP, proprioception_in (POST /in/{session_id}) and health.
EXPOSE 8080/tcp

ENTRYPOINT ["/proprioception"]
