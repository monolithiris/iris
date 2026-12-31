# syntax=docker/dockerfile:1
# SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
# SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

# OpenWatch server image: Linux host/serve only. Mount the game tree (or a data pack) and /config;
# join from Windows or Proton. Build from the repository root (see docker/README.md). Uses FROM scratch
# with embedded tzdata and CA bundle (zero BusyBox/Alpine GPL-2.0-only base userspace).

FROM golang:1.27.2-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG OW_COMMIT=docker
RUN CGO_ENABLED=0 go build -trimpath -tags owgcclock \
	-ldflags "-s -w -checklinkname=0 -X openwatch/internal/version.Commit=${OW_COMMIT}" \
	-o /out/OpenWatchServer ./cmd/openwatch \
	&& mkdir -p /out/app /out/config/local /out/config/profiles /out/config/logs /out/config/addons \
	&& chown -R 65532:65532 /out/app /out/config

FROM scratch
ARG OW_COMMIT=docker
ARG OW_SOURCE_URL=""
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build --chown=65532:65532 /out/app /app
COPY --from=build /out/OpenWatchServer /app/OpenWatchServer
COPY --from=build --chown=65532:65532 /out/config /config
COPY data /app/data
COPY LICENSE NOTICE REUSE.toml /app/
COPY LICENSES /app/LICENSES

WORKDIR /app
USER 65532:65532
VOLUME ["/config"]
EXPOSE 13724/tcp 13726/tcp 13728/tcp 13730/udp
ENV TZ=Etc/UTC \
	OPENWATCH_CONFIG_DIR=/config
LABEL org.opencontainers.image.title="OpenWatch server" \
	org.opencontainers.image.description="Linux host/serve image; mount /game (or /pack) and /config" \
	org.opencontainers.image.licenses="LicenseRef-OpenWatch-Snapshot-1.0" \
	org.opencontainers.image.source="${OW_SOURCE_URL}" \
	org.opencontainers.image.revision="${OW_COMMIT}"
ENTRYPOINT ["/app/OpenWatchServer", "__docker-entry"]
# Default: host from SOURCE_URL (+ optional GAME, PACK, ACCOUNT, BIND, NO_REPLAYS, MAX_RAM, MAX_MATCHES). ADVERTISE ignored.
CMD []
