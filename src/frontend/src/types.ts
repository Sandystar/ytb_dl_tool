export interface PortablePaths {
  appRootDir: string
  dataDir: string
  configsDir: string
  configFile: string
  logsDir: string
  binDir: string
  webViewDir: string
}

export interface SystemInfo {
  appName: string
  displayName: string
  version: string
  mode: 'desktop' | 'server'
  os: string
  arch: string
  goVersion: string
  paths: PortablePaths
  workDir: string
  serverPort: number
}

export interface ProxyConfig {
  enabled: boolean
  url: string
}

export interface DownloadBehaviorConfig {
  output_dir: string
  archive_filename: string
  output_template: string
}

export interface WebDAVConfig {
  enabled: boolean
  url: string
  username: string
  password: string
  password_set?: boolean
  remote_path: string
  full_sha256_verify: boolean
}

export interface GitSyncConfig {
  enabled: boolean
  remote_name: string
  remote_url: string
  branch: string
  auth_mode: 'token' | 'basic' | 'ssh' | 'none'
  token: string
  token_set?: boolean
  username: string
  password: string
  password_set?: boolean
  ssh_key_path: string
  author_name: string
  author_email: string
  commit_template: string
  max_file_size_mb: number
}

export interface ToolchainConfig {
  ytdlp_path: string
  ffmpeg_path: string
  ffprobe_path: string
  node_path: string
  git_path: string
  github_mirror: string
}

export interface PipelineStepsConfig {
  update_ytdlp: boolean
  download: boolean
  clean_noise: boolean
  archive_webdav: boolean
  git_sync: boolean
}

export interface ScheduleConfig {
  enabled: boolean
  mode: 'daily' | 'weekly' | 'cron'
  daily_time: string
  week_days: number[]
  cron_expr: string
  steps: PipelineStepsConfig
}

export interface BaseConfig {
  language: 'zh-CN' | 'en-US'
  theme: 'light' | 'dark' | 'system'
  log_level: 'debug' | 'info' | 'warn' | 'error'
  log_retention_days: number
  task_history_limit: number
  server_port: number
  work_dir: string
  cookie_file: string
  proxy: ProxyConfig
  download: DownloadBehaviorConfig
  webdav: WebDAVConfig
  git: GitSyncConfig
  toolchain: ToolchainConfig
  schedule: ScheduleConfig
}

export interface LogEntry {
  sequence: number
  occurredAt: string
  stream: 'system' | 'stdout' | 'stderr'
  taskId?: string
  sourceName?: string
  message: string
}

export interface AppLogEntry {
  sequence: number
  time: string
  level: string
  source: string
  message: string
}

export interface SourceTargetDTO {
  id: string
  url: string
  outputDirectory: string
  profile: string
  incremental: boolean
}

export interface SourceGroupDTO {
  id: string
  name: string
  targets: SourceTargetDTO[]
}

export interface KeywordGroupDTO {
  id: string
  terms: string[]
  caseSensitive: boolean
  referencedBy: string[]
  file: string
}

export interface FilterProfileDTO {
  id: string
  extends: string[]
  downloadConditions: string
  includeGroups: string[]
  excludeGroups: string[]
  matchFilter: string
  file: string
}

export interface WorkspaceRulesDocument {
  workConfigDir: string
  sources: SourceGroupDTO[]
  groups: KeywordGroupDTO[]
  profiles: FilterProfileDTO[]
  ytDlpConf: string
  cookieExists: boolean
  resolvedCookie: string
}

export interface WorkspaceRulesPayload {
  sources: SourceGroupDTO[]
  groups: KeywordGroupDTO[]
  profiles: FilterProfileDTO[]
  ytDlpConf: string
}

export interface SkippedVideo {
  mediaId: string
  title: string
  url: string
  reason: string
  playlistIndex: number | null
  playlistTotal: number | null
}

export interface DownloadedVideo {
  mediaId: string
  title: string
  url: string
  sourceName?: string
  filename?: string
}

export interface CustomDownloadRequest {
  url: string
  outputDirectory: string
  profile: string
  incremental: boolean
  name: string
}

export interface DownloadTaskView {
  id: string
  index: number
  name: string
  url: string
  outputDirectory: string
  outputTemplate: string
  archivePath: string
  command: string
  profile: string
  incremental: boolean
  matchFilter: string
  lastUpdateDate: string | null
  updateIntervalDays: number | null
  failureReason: string | null
  downloadedCount: number
  downloadedVideos: DownloadedVideo[]
  skippedVideos: SkippedVideo[]
  status: 'pending' | 'running' | 'succeeded' | 'failed' | 'cancelled'
}

export interface CurrentMediaProgress {
  title: string
  mediaId: string
  filename: string
  stage: string
  percent: number | null
  downloadedBytes: string
  totalBytes: string
  speed: string
  eta: string
}

export interface TelemetryItem {
  id: string
  label: string
  value: string
  detail: string
  status: 'ready' | 'standby' | 'warning' | 'error'
}

export interface DownloadSnapshot {
  revision: number
  phase: 'ready' | 'running' | 'cancelling' | 'completed'
  tasks: DownloadTaskView[]
  currentTaskId: string | null
  media: CurrentMediaProgress | null
  elapsedSeconds: number
  logs: LogEntry[]
  telemetry: TelemetryItem[]
  configError: string | null
}

export interface WebDAVStatus {
  configured: boolean
  online: boolean
  status: 'ready' | 'standby' | 'error'
  url: string
  remotePath: string
  pathNormalized: boolean
  message: string
  latencyMs: number
}

export interface ArchiveFileItem {
  id: string
  sourcePath: string
  relativePath: string
  remotePath: string
  extension: string
  size: number
  uploadedBytes: number
  videoTitle: string
  videoId: string
  videoDate: string
  videoYear: string
  metadataSource: string
  status:
    | 'inspecting'
    | 'ready'
    | 'invalid'
    | 'uploading'
    | 'verifying'
    | 'syncing_records'
    | 'deleted'
    | 'failed'
    | 'cancelled'
  message: string
}

export interface ArchiveSnapshot {
  revision: number
  phase:
    | 'ready'
    | 'inspecting'
    | 'planned'
    | 'running'
    | 'cancelling'
    | 'completed'
    | 'cancelled'
    | 'failed'
  sourceRoot: string
  remoteRoot: string
  webdav: WebDAVStatus
  extensions: string[]
  canStart: boolean
  files: ArchiveFileItem[]
  currentFileId: string | null
  totalBytes: number
  uploadedBytes: number
  syncedAuthors: number
  recordMessage: string
  logs: LogEntry[]
  error: string | null
}

export interface NoiseItem {
  id: string
  category: 'partial' | 'orphan_meta' | 'na_dir' | 'empty_dir' | 'remote_pending'
  location: 'local' | 'webdav'
  path: string
  relPath: string
  isDir: boolean
  size: number
  reason: string
}

export interface HygieneReport {
  scannedAt: string
  localRoot: string
  remoteScanned: boolean
  gitIgnoreSynced: boolean
  totalBytes: number
  items: NoiseItem[]
}

export interface HygieneCleanResult {
  removedCount: number
  freedBytes: number
  errors: string[]
  gitIgnoreSynced: boolean
}

export interface GitChangedFile {
  status: string
  path: string
  size: number
}

export interface GitFileDetail {
  path: string
  status: string
  size: number
  isBinary: boolean
  truncated: boolean
  diff: string
  content: string
}

export interface GitCommitSummary {
  hash: string
  date: string
  subject: string
}

export interface GitStatusSnapshot {
  available: boolean
  isRepo: boolean
  workDir: string
  branch: string
  remoteName: string
  remoteUrl: string
  clean: boolean
  ahead: number
  behind: number
  changedFiles: GitChangedFile[]
  recentCommits: GitCommitSummary[]
  oversizedFiles: GitChangedFile[]
  previewMessage: string
  error?: string
}

export interface GitSyncResult {
  skipped: boolean
  committed: boolean
  pushed: boolean
  commitHash: string
  commitMessage: string
  changedCount: number
  summary: string
}

export interface ToolStatusItem {
  id: 'yt-dlp' | 'ffmpeg' | 'ffprobe' | 'node' | 'git'
  name: string
  source: 'custom' | 'managed' | 'path' | 'missing'
  customPath: string
  resolvedPath: string
  installed: boolean
  currentVersion: string
  latestVersion: string
  updateAvailable: boolean
  canDownload: boolean
  busy: boolean
  progressPercent?: number
  stage?: string
  message?: string
}

export interface ToolchainSnapshot {
  revision: number
  managedDir: string
  checking: boolean
  updating: boolean
  tools: ToolStatusItem[]
  logs: LogEntry[]
}

export interface PipelineStepResult {
  step: string
  status: 'pending' | 'running' | 'succeeded' | 'skipped' | 'failed'
  summary: string
  durationMs: number
}

export interface PipelineRunRecord {
  id: string
  trigger: 'manual' | 'scheduled'
  startedAt: string
  finishedAt?: string
  status: 'running' | 'succeeded' | 'partial' | 'failed' | 'cancelled'
  currentStep?: string
  steps: PipelineStepResult[]
}

export interface AutomationSnapshot {
  revision: number
  enabled: boolean
  effectiveCron: string
  nextRuns: string[]
  running: boolean
  currentRun: PipelineRunRecord | null
  history: PipelineRunRecord[]
}

export interface TaskHistoryItem {
  id: string
  kind: 'download' | 'custom' | 'archive' | 'pipeline' | string
  trigger: 'manual' | 'scheduled' | string
  startedAt: string
  finishedAt: string
  durationMs: number
  status: 'running' | 'succeeded' | 'partial' | 'failed' | 'cancelled' | string
  targets: string[]
  newCount: number
  skippedCount: number
  failedCount: number
  summary: string
  error?: string
  downloadedVideos: DownloadedVideo[]
  skippedVideos: SkippedVideo[]
  failedDetails: string[]
  steps?: PipelineStepResult[]
}

export interface TaskHistorySummary {
  totalRuns: number
  successRuns: number
  partialRuns: number
  failedRuns: number
  cancelledRuns: number
  totalDownloaded: number
  totalSkipped: number
  totalFailed: number
  lastRunAt: string
  lastStatus: string
}

export interface TaskHistoryResponse {
  records: TaskHistoryItem[]
  summary: TaskHistorySummary
}

export interface FSItem {
  name: string
  path: string
  isDir: boolean
  size: number
}

export interface FSBrowseResult {
  currentPath: string
  parentPath: string
  roots: string[]
  items: FSItem[]
}
