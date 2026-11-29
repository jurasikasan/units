# The showcase's stand-in for a third party's thing; built from body/ as its
# context, on the body's own module (the MCP SDK).
FROM golang:1.27.3 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /out/phone ./showcase/phone

FROM alpine:3.22
COPY --from=build /out/phone /phone
EXPOSE 8080/tcp
ENTRYPOINT ["/phone"]
