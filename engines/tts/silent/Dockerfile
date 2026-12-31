FROM golang:1.27 AS build

WORKDIR /src
COPY go.mod *.go ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/silent .

FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=build /out/silent /silent

EXPOSE 8000/tcp

ENTRYPOINT ["/silent"]
