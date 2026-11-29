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

# Stage 3: Ultra-Slim glibc Base (~38 MB compressed; zero pre-bundled media/VCS tools — all downloaded on-demand via Web UI into /app/data/bin)
FROM debian:bookworm-slim
RUN apt-get update && \
    apt-get install -y --no-install-recommends \
      ca-certificates tzdata libcurl4 libstdc++6 libatomic1 openssh-client && \
    rm -rf /var/lib/apt/lists/*

WORKDIR /app
COPY --from=backend-builder /out/ytb-dl-server /app/ytb-dl-server
COPY data.sample /app/data.sample

ENV TZ=Asia/Shanghai
ENV YTB_DL_DATA_DIR=/app/data
ENV PORT=8080

VOLUME ["/app/data", "/work"]
EXPOSE 8080

ENTRYPOINT ["/app/ytb-dl-server"]
