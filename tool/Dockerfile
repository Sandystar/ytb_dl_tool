# Build from repository root: docker build -f tool/Dockerfile -t ytb_dl_tool .

# Stage 1: Build Vue 3 + TypeScript + Tailwind CSS Frontend natively on host arch
FROM --platform=$BUILDPLATFORM node:22-alpine AS frontend-builder
WORKDIR /build/frontend
COPY src/frontend/package.json src/frontend/package-lock.json* ./
RUN npm ci || npm install
COPY src/frontend/ ./
RUN npm run build

# Stage 2: Cross-compile Headless Go Web Server natively on host arch (-tags server, zero GUI/WebView dependencies)
FROM --platform=$BUILDPLATFORM golang:1.23-alpine AS backend-builder
ARG TARGETOS
ARG TARGETARCH
WORKDIR /build/src
COPY src/go.mod src/go.sum ./
RUN go mod download
COPY src/frontend/embed.go ./frontend/embed.go
COPY src/cmd/ ./cmd/
COPY src/internal/ ./internal/
COPY --from=frontend-builder /build/frontend/dist ./frontend/dist
RUN CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH:-amd64} \
    go build -trimpath -ldflags="-s -w" -tags server -o /out/ytb_dl_tool ./cmd/server

# Stage 3: Ultra-Slim glibc Runtime (required by managed Linux binaries in /app/data/bin: yt-dlp, ffmpeg, node, dugite git)
FROM debian:bookworm-slim
RUN apt-get update && \
    apt-get install -y --no-install-recommends \
      ca-certificates \
      tzdata \
      libcurl4 \
      libstdc++6 \
      libatomic1 \
      openssh-client && \
    rm -rf /var/lib/apt/lists/*

WORKDIR /app
COPY --from=backend-builder /out/ytb_dl_tool /app/ytb_dl_tool
COPY data.sample /app/data.sample

RUN mkdir -p /app/data /work

ENV TZ=Asia/Shanghai \
    YTB_DL_DATA_DIR=/app/data \
    PORT=8080

VOLUME ["/app/data", "/work"]
EXPOSE 8080

ENTRYPOINT ["/app/ytb_dl_tool"]
