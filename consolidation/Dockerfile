FROM golang:1.27.3 AS build

WORKDIR /src

# Module graph first: this layer stays cached until go.mod/go.sum change.
COPY go.mod go.sum ./
RUN go mod download

COPY . .
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /out/ ./cmd/consolidation ./cmd/standin

# The stand-in for a model: the showcase's.
FROM alpine:3.22 AS standin
COPY --from=build /out/standin /standin
USER 65532
ENTRYPOINT ["/standin"]

FROM alpine:3.22
RUN adduser -D -H -u 65532 consolidation
COPY --from=build /out/consolidation /consolidation
USER 65532
EXPOSE 8080/tcp
ENTRYPOINT ["/consolidation"]
