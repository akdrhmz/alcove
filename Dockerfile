# syntax=docker/dockerfile:1
# Stage 1: Zero-dependency Go build. Base images are pinned by tag AND digest
# so a retagged upstream image cannot silently change the build or runtime.
FROM golang:1.26.12-alpine@sha256:4d2cf55d41880773be5cf6ad35fbdd53d3555d44e476a7892594482eac973bbe AS builder
WORKDIR /src
COPY go.mod ./
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/alcove ./cmd/alcove

# Stage 2: Minimal runtime with Compose, cloud access and restore tools (pinned base).
FROM alpine:3.21@sha256:bc21487101ae47172509130ee1092cc273a831968d64b617776d1f69c81e42ab
RUN apk add --no-cache \
      ca-certificates \
      tzdata \
      docker-cli \
      docker-cli-compose \
      rclone \
      restic
RUN addgroup -g 10001 -S alcove && adduser -S -D -H -u 10001 -G alcove alcove
WORKDIR /app
COPY --from=builder /out/alcove /usr/local/bin/alcove
RUN mkdir -p /data /data/.cache && chown -R alcove:alcove /data

# Inside the container the service listens on all interfaces; exposure is
# controlled by the host-side port binding (docker-compose.yml binds loopback
# only). Never publish this port directly to the internet without a proxy.
ENV ALCOVE_LISTEN=0.0.0.0:8080 \
    ALCOVE_DATA_DIR=/data \
    ALCOVE_STACKS_DIR=/data/stacks \
    HOME=/data \
    XDG_CACHE_HOME=/data/.cache

VOLUME ["/data"]
EXPOSE 8080

# Drop root: the service runs as the unprivileged alcove user (uid 10001).
USER alcove

HEALTHCHECK --interval=30s --timeout=5s --start-period=5s --retries=3 \
  CMD ["/usr/local/bin/alcove", "-healthcheck"]

ENTRYPOINT ["/usr/local/bin/alcove"]
