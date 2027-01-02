FROM golang:1.25.14-trixie AS build
RUN apt-get update \
    && apt-get install -y --no-install-recommends libvips-dev \
    && apt-get clean \
    && find /var/lib/apt/lists -type f -delete
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/journey-server ./cmd/journey-server
COPY internal ./internal
COPY migrations ./migrations
RUN CGO_ENABLED=1 go build -trimpath -ldflags="-s -w" -o /out/journey-server ./cmd/journey-server

FROM debian:trixie-slim
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates libwebp-dev libturbojpeg0 libvips42t64 ffmpeg \
    && apt-get clean \
    && find /var/lib/apt/lists -type f -delete
COPY --from=build /out/journey-server /usr/local/bin/journey-server
ENV VIPS_BLOCK_UNTRUSTED=1
# glibc는 큰 블록을 해제할 때마다 mmap 기준을 올려, 큰 사진을 변환한 뒤의 메모리를 돌려주지 않는다.
# 값을 정하면 기준이 바뀌지 않는다. https://man7.org/linux/man-pages/man3/mallopt.3.html
ENV MALLOC_ARENA_MAX=2 MALLOC_MMAP_THRESHOLD_=262144 MALLOC_TRIM_THRESHOLD_=262144
USER 10001:10001
EXPOSE 8080 9090
ENTRYPOINT ["/usr/local/bin/journey-server"]
