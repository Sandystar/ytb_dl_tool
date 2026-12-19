# Youtube DL (`ytb_dl_tool`) v2.0.0

Cross-platform YouTube channel/playlist archival & automation tool built with **Go + Wails + Vue 3 + TypeScript + Tailwind CSS**.  
Supports **Windows Portable Desktop** (single executable + `./data/` directory, zero global registry/AppData writes) and **Multi-Arch Docker Web Server** (`linux/amd64`, `linux/arm64`).

## Key Features (v2.0.0)

- **7-Page Dashboard UI**:
  1. **Overview (`overview`)** — KPI summary cards, task history filters, expandable run details, and pagination.
  2. **Download (`download`)** — Live progress card, preset sources, and custom ad-hoc URL download.
  3. **Archive (`archive`)** — WebDAV cold backup, noise hygiene scanner/cleaner, and Git sync.
  4. **Scheduler (`scheduler`)** — Automated cron/daily/weekly pipeline with selectable steps.
  5. **Settings (`settings`)** — Subscriptions & filters, download & proxy, archive & sync, and managed toolchain.
  6. **System (`system`)** — Language (`zh-CN` / `en-US`), theme (`dark` / `light`), log level, retention, task history limit, and server port.
  7. **Logs (`logs`)** — Dedicated full-height real-time monospace log viewer.
- **Inaccessible Video Handling**: Members-only, private, removed, copyright-blocked, geo-restricted, age-restricted, and upcoming premiere videos are classified as `skipped` (inaccessible) and never falsely fail a download task.
- **Portable Data Storage**: All configs, logs, WebView2 cache, and task history live in `./data/` (overridable via `YTB_DL_DATA_DIR`).

## Repository Layout

```text
├── .github/workflows/   # CI/CD (Windows portable ZIP + multi-arch GHCR Docker)
├── data.sample/         # Sanitized default config & data template
├── src/                 # Go + Wails + Vue 3 source code
│   ├── cmd/desktop/     # Wails desktop entry (//go:build !server)
│   ├── cmd/server/      # Headless HTTP/SSE server entry (//go:build server)
│   ├── frontend/        # Vue 3 + Vite + TS + Tailwind CSS
│   └── internal/        # Core business logic, config, logger, version
└── tool/                # Build, release, Dockerfile & docker-compose scripts
```

## Build & Deployment

### Windows Portable ZIP

```bat
tool\build_windows.bat
```

Outputs `dist\ytb_dl_tool-<version>.zip` containing `ytb_dl_tool.exe` and `data\`.

### Docker (Multi-Arch)

```bash
# Build from repository root
docker build -f tool/Dockerfile -t ytb_dl_tool .

# Or run with Docker Compose
docker compose -f tool/docker-compose.yml up -d
```

### Release

```bat
tool\release.bat
```
