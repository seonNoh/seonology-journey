FROM golang:1.25.14-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/journey-server ./cmd/journey-server
COPY internal ./internal
COPY migrations ./migrations
RUN CGO_ENABLED=1 go build -trimpath -ldflags="-s -w" -o /out/journey-server ./cmd/journey-server

FROM debian:trixie-slim
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates libwebp-dev libturbojpeg0 \
    && apt-get clean \
    && find /var/lib/apt/lists -type f -delete
COPY --from=build /out/journey-server /usr/local/bin/journey-server
USER 10001:10001
EXPOSE 8080 9090
ENTRYPOINT ["/usr/local/bin/journey-server"]
