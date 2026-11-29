# Stage 1: Build Vue 3 + TypeScript + Tailwind CSS Frontend natively on host arch
FROM --platform=$BUILDPLATFORM node:22-alpine AS frontend-builder
WORKDIR /src/frontend
COPY frontend/package*.json ./
RUN npm ci
COPY frontend/ ./
RUN npm run build

# Stage 2: Cross-compile Headless Go Web Server natively on host arch (-tags server, zero GUI/WebView dependencies)
FROM --platform=$BUILDPLATFORM golang:1.23-alpine AS backend-builder
ARG TARGETOS
ARG TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY frontend/embed.go ./frontend/embed.go
COPY --from=frontend-builder /src/frontend/dist ./frontend/dist
RUN CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH:-amd64} \
    go build -trimpath -ldflags="-s -w" -tags server -o /out/ytb-dl-server ./cmd/server

# Stage 3: Lightweight glibc Runtime Image (no X11/Mesa bloat; static yt-dlp FFmpeg-Builds + yt-dlp_linux)
FROM debian:bookworm-slim
ARG TARGETARCH
RUN apt-get update && \
    apt-get install -y --no-install-recommends \
      ca-certificates tzdata git openssh-client nodejs curl xz-utils && \
    rm -rf /var/lib/apt/lists/* && \
    YTDLP_BIN="yt-dlp_linux" && \
    FFMPEG_PKG="ffmpeg-master-latest-linux64-gpl.tar.xz" && \
    if [ "$TARGETARCH" = "arm64" ]; then \
      YTDLP_BIN="yt-dlp_linux_aarch64"; \
      FFMPEG_PKG="ffmpeg-master-latest-linuxarm64-gpl.tar.xz"; \
    fi && \
    curl -fsSL "https://github.com/yt-dlp/yt-dlp/releases/latest/download/${YTDLP_BIN}" -o /usr/local/bin/yt-dlp && \
    chmod 0755 /usr/local/bin/yt-dlp && \
    curl -fsSL "https://github.com/yt-dlp/FFmpeg-Builds/releases/latest/download/${FFMPEG_PKG}" | \
      tar -xJ --strip-components=2 -C /usr/local/bin --wildcards "*/bin/ffmpeg" "*/bin/ffprobe" && \
    chmod 0755 /usr/local/bin/ffmpeg /usr/local/bin/ffprobe

WORKDIR /app
COPY --from=backend-builder /out/ytb-dl-server /app/ytb-dl-server
COPY data.sample /app/data.sample

ENV TZ=Asia/Shanghai
ENV YTB_IN_DOCKER=1
ENV YTB_DL_DATA_DIR=/app/data
ENV PORT=8080

VOLUME ["/app/data", "/work"]
EXPOSE 8080

ENTRYPOINT ["/app/ytb-dl-server"]
