# Youtube DL v2.0.0 Refactor Plan

## 1. Confirmed Decisions
- **Version & Brand**: `Version = "2.0.0"`, `AppName = "ytb_dl_tool"`, `DisplayName = "Youtube DL"` (`src/internal/version/version.go`).
- **Repository Layout**: `src/` + `tool/` + `.doc/` (aligned with `kikoeru_download_tool` and `go-wails-vue-app`).
- **Config Compatibility**: Keep `./data/configs/{base.toml, sources.toml, source-updates.toml, yt-dlp.conf, keywords/groups.toml, keywords/profiles.toml}` 100% compatible. Add `task_history_limit` (default `200`) to `base.toml`. Add `./data/task_history.json` for persistent task history.
- **Inaccessible Video Fix**: Videos that cannot be accessed (VIP / members-only / private / hidden / unavailable / removed / copyright / geo-blocked / age-restricted / upcoming premiere / YouTube Premium) MUST be classified as `skipped` (inaccessible) and NEVER mark the download task as `failed`, even when `yt-dlp` exits early without `[download] Finished downloading playlist:` (e.g. incremental `--break-on-existing`, single videos, channel tabs).
- **7-Page SublinkPro UI** (`tool-dashboard-ui`):
  1. `overview` — 任务总览 (Default homepage, 4 KPI cards, filter toolbar, expandable table + mobile cards, pagination)
  2. `download` — 下载中心 (Live progress card + 50/50 split: Preset Sources left | Custom Ad-Hoc Download right; NO embedded log drawer)
  3. `archive` — 归档备份 (WebDAV cold backup + Noise hygiene + Git sync; NO embedded log drawer)
  4. `scheduler` — 定时任务 (2 equal-baseline Next/Last Run cards + 50/50 split: Schedule Config left | Pipeline Steps right with Select All/None)
  5. `settings` — 功能设置 (4 tabs: 订阅与过滤 / 下载与代理 / 归档与同步 / 工具链托管)
  6. `system` — 系统设置 (2-col horizontal form: Language, Theme, Log Level, Log Retention Days, Task History Limit, Server Port)
  7. `logs` — 日志 (Dedicated full-height monospace viewer, always last in sidebar)

## 2. Backend-Frontend Shared Contract

### RPC Methods (`AppService` -> `POST /api/<Method>` & Wails Binding)
Existing:
- `GetSystemInfo() SystemInfo`
- `GetConfig() BaseConfig`
- `UpdateConfig(next BaseConfig) (BaseConfig, error)`
- `GetWorkspaceRules() (WorkspaceRulesDocument, error)`
- `ValidateWorkspaceRules(payload WorkspaceRulesPayload) error`
- `SaveWorkspaceRules(payload WorkspaceRulesPayload) (WorkspaceRulesDocument, error)`
- `GetDownloadSnapshot() DownloadSnapshot`
- `ReloadDownloads() (DownloadSnapshot, error)`
- `StartDownload(taskIDs []string) (DownloadSnapshot, error)`
- `CancelDownload() DownloadSnapshot`
- `ClearDownloadLogs() DownloadSnapshot`
- `TestProxy(cfg ProxyConfig) (string, error)`
- `TestWebDAV(cfg WebDAVConfig) WebDAVStatus`
- `GetArchiveSnapshot() ArchiveSnapshot`
- `PlanArchive() (ArchiveSnapshot, error)`
- `StartArchive() (ArchiveSnapshot, error)`
- `CancelArchive() ArchiveSnapshot`
- `ScanNoise(includeRemote bool) (HygieneReport, error)`
- `CleanNoise(selectedIDs []string, includeRemote bool) (HygieneCleanResult, error)`
- `GetGitStatus() GitStatusSnapshot`
- `TestGitConnection() (string, error)`
- `TestGitConfig(cfg GitSyncConfig) (string, error)`
- `SyncGitNow(customMessage string) (GitSyncResult, error)`
- `GetGitFileDetail(relPath string) (GitFileDetail, error)`
- `SetToolCustomPath(req SetToolPathRequest) (ToolchainSnapshot, error)`
- `GetToolchainSnapshot() ToolchainSnapshot`
- `CheckToolchainUpdates() (ToolchainSnapshot, error)`
- `InstallOrUpdateTool(toolID string) (ToolchainSnapshot, error)`
- `InstallAllTools() (ToolchainSnapshot, error)`
- `ImportToolsFromDirectory(dirPath string) (int, error)`
- `GetAutomationSnapshot() AutomationSnapshot`
- `TriggerPipelineNow() (AutomationSnapshot, error)`
- `CancelPipeline() AutomationSnapshot`
- `ChooseNativePath(req ChoosePathRequest) (string, error)`
- `BrowseServerFS(targetPath string) (FSBrowseResult, error)`

New:
- `StartCustomDownload(req CustomDownloadRequest) (DownloadSnapshot, error)`
- `GetTaskHistory() TaskHistoryResponse`
- `DeleteTaskHistory(id string) error`
- `ClearTaskHistory() error`
- `GetAppLogs() []AppLogEntry`
- `ClearAppLogs() error`

### Events (Wails `EventsOn` & Web SSE `/api/events`)
- `state:download` -> `DownloadSnapshot`
- `state:archive` -> `ArchiveSnapshot`
- `state:toolchain` -> `ToolchainSnapshot`
- `state:automation` -> `AutomationSnapshot`
- `state:history` -> `TaskHistoryResponse`
- `log:entry` -> `AppLogEntry`

### New/Updated JSON Structs
- `SystemInfo`: adds `appName: string`, `displayName: string`
- `BaseConfig`: adds `task_history_limit: number` (default 200)
- `DownloadTaskView`: adds `downloadedCount: number`, `downloadedVideos: DownloadedVideo[]`
- `DownloadedVideo`: `{ mediaId, title, url, sourceName?, filename? }`
- `CustomDownloadRequest`: `{ url, outputDirectory, profile, incremental, name }`
- `AppLogEntry`: `{ sequence, time, level, source, message }`
- `TaskHistoryItem`: `{ id, kind, trigger, startedAt, finishedAt, durationMs, status, targets, newCount, skippedCount, failedCount, summary, error?, downloadedVideos, skippedVideos, failedDetails, steps? }`
- `TaskHistorySummary`: `{ totalRuns, successRuns, partialRuns, failedRuns, cancelledRuns, totalDownloaded, totalSkipped, totalFailed, lastRunAt, lastStatus }`
- `TaskHistoryResponse`: `{ records: TaskHistoryItem[], summary: TaskHistorySummary }`
