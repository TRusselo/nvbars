FROM docker.io/oven/bun:1 AS ui
WORKDIR /src/web
COPY web/package.json web/bun.lock ./
RUN bun install --frozen-lockfile
COPY web/ ./
RUN bun run build

# go-nvml needs cgo, so build and run on the same glibc.
FROM docker.io/library/golang:1.27-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=ui /src/web/dist ./web/dist
RUN CGO_CFLAGS=-Wno-deprecated-declarations go build -trimpath -ldflags="-s -w" -o /nvbars ./cmd/nvbars

FROM docker.io/library/debian:bookworm-slim
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /nvbars /usr/local/bin/nvbars
# Lets nvbars leave itself out of the list of containers that use the GPUs.
LABEL io.github.trusselo.nvbars="true" \
      org.opencontainers.image.source="https://github.com/TRusselo/nvbars" \
      org.opencontainers.image.licenses="GPL-3.0-only"
# "utility" makes the NVIDIA runtime mount libnvidia-ml.
ENV NVIDIA_DRIVER_CAPABILITIES=utility NVBARS_AUDIT_LOG=/data/audit.jsonl NVBARS_SETTINGS=/data/settings.json NVBARS_EVENTS_LOG=/data/events.jsonl \
    NVBARS_UNRAID_TEMPLATES=/unraid/templates NVBARS_UNRAID_UPDATE_STATUS=/unraid/unraid-update-status.json
VOLUME /data
EXPOSE 9800
HEALTHCHECK --interval=30s --timeout=5s --start-period=20s --retries=3 CMD ["nvbars", "-health"]
ENTRYPOINT ["nvbars"]
