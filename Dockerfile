# feed-my-accounting in a container: the program, Chromium for the portals and sevDesk, rclone for
# the storage. Everything it keeps — config.yaml and the files beside it — is in /data.
#
#   docker run -d --name feed-my-accounting --network host -v fma-data:/data \
#     ghcr.io/rummeyer/feed-my-accounting
#
# Then http://<host>:8595. See README, "Docker".

FROM --platform=$BUILDPLATFORM golang:1.26-bookworm AS build
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/feed-my-accounting .

# rclone as rclone.org builds it: Debian's is too old for iCloud.
FROM --platform=$BUILDPLATFORM debian:bookworm-slim AS rclone
ARG TARGETARCH
RUN apt-get update && apt-get install -y --no-install-recommends curl ca-certificates unzip \
 && curl -fsSLo /tmp/rclone.zip "https://downloads.rclone.org/rclone-current-linux-${TARGETARCH}.zip" \
 && unzip -q /tmp/rclone.zip -d /tmp && mv /tmp/rclone-*-linux-${TARGETARCH}/rclone /rclone

FROM debian:bookworm-slim
RUN apt-get update \
 && apt-get install -y --no-install-recommends chromium poppler-utils ca-certificates tzdata fonts-dejavu-core \
 && rm -rf /var/lib/apt/lists/* \
 && useradd --create-home --uid 1000 fma \
 && mkdir -p /app /data && chown fma:fma /app /data
COPY --from=build /out/feed-my-accounting /app/feed-my-accounting
COPY --from=rclone /rclone /usr/local/bin/rclone
COPY docker-entrypoint.sh /app/docker-entrypoint.sh
USER fma
ENV TZ=Europe/Berlin
WORKDIR /data
VOLUME /data
EXPOSE 8595
ENTRYPOINT ["/app/docker-entrypoint.sh"]

LABEL org.opencontainers.image.source="https://github.com/rummeyer/feed-my-accounting" \
      org.opencontainers.image.description="Feeds sevDesk or DATEV with receipts, travel expenses and the customer invoice" \
      org.opencontainers.image.licenses="PolyForm-Noncommercial-1.0.0"
