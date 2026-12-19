package domain

import "ytb-dl-tool/internal/config"

// SystemInfo exposes runtime mode, portable paths, and quick telemetry.
type SystemInfo struct {
	Version     string               `json:"version"`
	AppName     string               `json:"appName"`
	DisplayName string               `json:"displayName"`
	Mode        string               `json:"mode"` // "desktop" | "server"
	OS          string               `json:"os"`
	Arch        string               `json:"arch"`
	GoVersion   string               `json:"goVersion"`
	Paths       config.PortablePaths `json:"paths"`
	WorkDir     string               `json:"workDir"`
	ServerPort  int                  `json:"serverPort"`
}

// LogEntry represents one structured console/task log line.
type LogEntry struct {
	Sequence   int64  `json:"sequence"`
	OccurredAt string `json:"occurredAt"`
	Stream     string `json:"stream"` // "system" | "stdout" | "stderr"
	TaskID     string `json:"taskId,omitempty"`
	SourceName string `json:"sourceName,omitempty"`
	Message    string `json:"message"`
}

// --- Workspace Business Config Models (ytb_dl_work/.config/) ---

type SourceTargetDTO struct {
	ID              string `json:"id"`
	URL             string `json:"url"`
	OutputDirectory string `json:"outputDirectory"`
	Profile         string `json:"profile"`
	Incremental     bool   `json:"incremental"`
}

type SourceGroupDTO struct {
	ID      string            `json:"id"`
	Name    string            `json:"name"`
	Targets []SourceTargetDTO `json:"targets"`
}

type KeywordGroupDTO struct {
	ID            string   `json:"id"`
	Terms         []string `json:"terms"`
	CaseSensitive bool     `json:"caseSensitive"`
	ReferencedBy  []string `json:"referencedBy"`
	File          string   `json:"file"`
}

type FilterProfileDTO struct {
	ID                 string   `json:"id"`
	Extends            []string `json:"extends"`
	DownloadConditions string   `json:"downloadConditions"`
	IncludeGroups      []string `json:"includeGroups"`
	ExcludeGroups      []string `json:"excludeGroups"`
	MatchFilter        string   `json:"matchFilter"`
	File               string   `json:"file"`
}

type WorkspaceRulesDocument struct {
	WorkConfigDir  string             `json:"workConfigDir"`
	Sources        []SourceGroupDTO   `json:"sources"`
	Groups         []KeywordGroupDTO  `json:"groups"`
	Profiles       []FilterProfileDTO `json:"profiles"`
	YtDlpConf      string             `json:"ytDlpConf"`
	CookieExists   bool               `json:"cookieExists"`
	ResolvedCookie string             `json:"resolvedCookie"`
}

type WorkspaceRulesPayload struct {
	Sources   []SourceGroupDTO   `json:"sources"`
	Groups    []KeywordGroupDTO  `json:"groups"`
	Profiles  []FilterProfileDTO `json:"profiles"`
	YtDlpConf string             `json:"ytDlpConf"`
}

// --- Download Workbench Models ---

type SkippedVideo struct {
	MediaID       string `json:"mediaId"`
	Title         string `json:"title"`
	URL           string `json:"url"`
	Reason        string `json:"reason"`
	PlaylistIndex *int   `json:"playlistIndex"`
	PlaylistTotal *int   `json:"playlistTotal"`
}

type DownloadedVideo struct {
	MediaID    string `json:"mediaId"`
	Title      string `json:"title"`
	URL        string `json:"url"`
	SourceName string `json:"sourceName,omitempty"`
	Filename   string `json:"filename,omitempty"`
}

type CustomDownloadRequest struct {
	URL             string `json:"url"`
	OutputDirectory string `json:"outputDirectory"`
	Profile         string `json:"profile"`
	Incremental     bool   `json:"incremental"`
	Name            string `json:"name"`
}

type DownloadTaskView struct {
	ID                 string            `json:"id"`
	Index              int               `json:"index"`
	Name               string            `json:"name"`
	URL                string            `json:"url"`
	OutputDirectory    string            `json:"outputDirectory"`
	OutputTemplate     string            `json:"outputTemplate"`
	ArchivePath        string            `json:"archivePath"`
	Command            string            `json:"command"`
	Profile            string            `json:"profile"`
	Incremental        bool              `json:"incremental"`
	MatchFilter        string            `json:"matchFilter"`
	LastUpdateDate     *string           `json:"lastUpdateDate"`
	UpdateIntervalDays *int              `json:"updateIntervalDays"`
	FailureReason      *string           `json:"failureReason"`
	SkippedVideos      []SkippedVideo    `json:"skippedVideos"`
	DownloadedCount    int               `json:"downloadedCount"`
	DownloadedVideos   []DownloadedVideo `json:"downloadedVideos"`
	Status             string            `json:"status"` // "pending" | "running" | "succeeded" | "failed" | "cancelled"
}

type CurrentMediaProgress struct {
	Title           string   `json:"title"`
	MediaID         string   `json:"mediaId"`
	Filename        string   `json:"filename"`
	Stage           string   `json:"stage"`
	Percent         *float64 `json:"percent"`
	DownloadedBytes string   `json:"downloadedBytes"`
	TotalBytes      string   `json:"totalBytes"`
	Speed           string   `json:"speed"`
	ETA             string   `json:"eta"`
}

type TelemetryItem struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Value  string `json:"value"`
	Detail string `json:"detail"`
	Status string `json:"status"` // "ready" | "standby" | "warning" | "error"
}

type DownloadSnapshot struct {
	Revision       int64                 `json:"revision"`
	Phase          string                `json:"phase"` // "ready" | "running" | "cancelling" | "completed"
	Tasks          []DownloadTaskView    `json:"tasks"`
	CurrentTaskID  *string               `json:"currentTaskId"`
	Media          *CurrentMediaProgress `json:"media"`
	ElapsedSeconds int64                 `json:"elapsedSeconds"`
	Logs           []LogEntry            `json:"logs"`
	Telemetry      []TelemetryItem       `json:"telemetry"`
	ConfigError    *string               `json:"configError"`
}

// --- WebDAV & Video Archive Models ---

type WebDAVStatus struct {
	Configured     bool   `json:"configured"`
	Online         bool   `json:"online"`
	Status         string `json:"status"` // "ready" | "standby" | "error"
	URL            string `json:"url"`
	RemotePath     string `json:"remotePath"`
	PathNormalized bool   `json:"pathNormalized"`
	Message        string `json:"message"`
	LatencyMs      int64  `json:"latencyMs"`
}

type ArchiveFileItem struct {
	ID             string `json:"id"`
	SourcePath     string `json:"sourcePath"`
	RelativePath   string `json:"relativePath"`
	RemotePath     string `json:"remotePath"`
	Extension      string `json:"extension"`
	Size           int64  `json:"size"`
	UploadedBytes  int64  `json:"uploadedBytes"`
	VideoTitle     string `json:"videoTitle"`
	VideoID        string `json:"videoId"`
	VideoDate      string `json:"videoDate"`
	VideoYear      string `json:"videoYear"`
	MetadataSource string `json:"metadataSource"` // "info_json" | "ffprobe" | "path"
	Status         string `json:"status"`         // "inspecting" | "ready" | "invalid" | "uploading" | "verifying" | "syncing_records" | "deleted" | "failed" | "cancelled"
	Message        string `json:"message"`
}

type ArchiveSnapshot struct {
	Revision       int64             `json:"revision"`
	Phase          string            `json:"phase"` // "ready" | "inspecting" | "planned" | "running" | "cancelling" | "completed" | "cancelled" | "failed"
	SourceRoot     string            `json:"sourceRoot"`
	RemoteRoot     string            `json:"remoteRoot"`
	WebDAV         WebDAVStatus      `json:"webdav"`
	Extensions     []string          `json:"extensions"`
	CanStart       bool              `json:"canStart"`
	Files          []ArchiveFileItem `json:"files"`
	CurrentFileID  *string           `json:"currentFileId"`
	TotalBytes     int64             `json:"totalBytes"`
	UploadedBytes  int64             `json:"uploadedBytes"`
	SyncedAuthors  int               `json:"syncedAuthors"`
	RecordMessage  string            `json:"recordMessage"`
	Logs           []LogEntry        `json:"logs"`
	Error          *string           `json:"error"`
}

// --- Workspace Hygiene / Noise Cleanup Models ---

type NoiseItem struct {
	ID       string `json:"id"`
	Category string `json:"category"` // "partial" | "orphan_meta" | "na_dir" | "empty_dir" | "remote_pending"
	Location string `json:"location"` // "local" | "webdav"
	Path     string `json:"path"`
	RelPath  string `json:"relPath"`
	IsDir    bool   `json:"isDir"`
	Size     int64  `json:"size"`
	Reason   string `json:"reason"`
}

type HygieneReport struct {
	ScannedAt       string      `json:"scannedAt"`
	LocalRoot       string      `json:"localRoot"`
	RemoteScanned   bool        `json:"remoteScanned"`
	GitIgnoreSynced bool        `json:"gitIgnoreSynced"`
	TotalBytes      int64       `json:"totalBytes"`
	Items           []NoiseItem `json:"items"`
}

type HygieneCleanResult struct {
	RemovedCount    int      `json:"removedCount"`
	FreedBytes      int64    `json:"freedBytes"`
	Errors          []string `json:"errors"`
	GitIgnoreSynced bool     `json:"gitIgnoreSynced"`
}

// --- Git Sync Models ---

type GitChangedFile struct {
	Status string `json:"status"`
	Path   string `json:"path"`
	Size   int64  `json:"size"`
}

type GitFileDetail struct {
	Path      string `json:"path"`
	Status    string `json:"status"`
	Size      int64  `json:"size"`
	IsBinary  bool   `json:"isBinary"`
	Truncated bool   `json:"truncated"`
	Diff      string `json:"diff"`
	Content   string `json:"content"`
}

type GitCommitSummary struct {
	Hash    string `json:"hash"`
	Date    string `json:"date"`
	Subject string `json:"subject"`
}

type GitStatusSnapshot struct {
	Available       bool               `json:"available"`
	IsRepo          bool               `json:"isRepo"`
	WorkDir         string             `json:"workDir"`
	Branch          string             `json:"branch"`
	RemoteName      string             `json:"remoteName"`
	RemoteURL       string             `json:"remoteUrl"`
	Clean           bool               `json:"clean"`
	Ahead           int                `json:"ahead"`
	Behind          int                `json:"behind"`
	ChangedFiles    []GitChangedFile   `json:"changedFiles"`
	RecentCommits   []GitCommitSummary `json:"recentCommits"`
	OversizedFiles  []GitChangedFile   `json:"oversizedFiles"`
	PreviewMessage  string             `json:"previewMessage"`
	Error           string             `json:"error,omitempty"`
}

type GitSyncResult struct {
	Skipped       bool   `json:"skipped"`
	Committed     bool   `json:"committed"`
	Pushed        bool   `json:"pushed"`
	CommitHash    string `json:"commitHash"`
	CommitMessage string `json:"commitMessage"`
	ChangedCount  int    `json:"changedCount"`
	Summary       string `json:"summary"`
}

// --- Toolchain Management Models ---

type ToolStatusItem struct {
	ID              string   `json:"id"` // "yt-dlp" | "ffmpeg" | "ffprobe" | "node" | "git"
	Name            string   `json:"name"`
	Source          string   `json:"source"`     // "custom" | "managed" | "path" | "missing"
	CustomPath      string   `json:"customPath"` // configured override in base.toml
	ResolvedPath    string   `json:"resolvedPath"`
	Installed       bool     `json:"installed"`
	CurrentVersion  string   `json:"currentVersion"`
	LatestVersion   string   `json:"latestVersion"`
	UpdateAvailable bool     `json:"updateAvailable"`
	CanDownload     bool     `json:"canDownload"`
	Busy            bool     `json:"busy"`
	ProgressPercent *float64 `json:"progressPercent,omitempty"`
	Stage           string   `json:"stage,omitempty"`
	Message         string   `json:"message,omitempty"`
}

type ToolchainSnapshot struct {
	Revision  int64            `json:"revision"`
	ManagedDir string          `json:"managedDir"`
	Checking  bool             `json:"checking"`
	Updating  bool             `json:"updating"`
	Tools     []ToolStatusItem `json:"tools"`
	Logs      []LogEntry       `json:"logs"`
}

// --- Automation Pipeline & Cron Scheduler Models ---

type PipelineStepResult struct {
	Step       string `json:"step"`
	Status     string `json:"status"` // "pending" | "running" | "succeeded" | "skipped" | "failed"
	Summary    string `json:"summary"`
	DurationMs int64  `json:"durationMs"`
}

type PipelineRunRecord struct {
	ID          string               `json:"id"`
	Trigger     string               `json:"trigger"` // "manual" | "scheduled"
	StartedAt   string               `json:"startedAt"`
	FinishedAt  string               `json:"finishedAt,omitempty"`
	Status      string               `json:"status"` // "running" | "succeeded" | "partial" | "failed" | "cancelled"
	CurrentStep string               `json:"currentStep,omitempty"`
	Steps       []PipelineStepResult `json:"steps"`
}

type AutomationSnapshot struct {
	Revision       int64               `json:"revision"`
	Enabled        bool                `json:"enabled"`
	EffectiveCron  string              `json:"effectiveCron"`
	NextRuns       []string            `json:"nextRuns"`
	Running        bool                `json:"running"`
	CurrentRun     *PipelineRunRecord  `json:"currentRun"`
	History        []PipelineRunRecord `json:"history"`
}

// --- Server/Web Controlled Directory Browser ---

type FSItem struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	IsDir bool   `json:"isDir"`
	Size  int64  `json:"size"`
}

type FSBrowseResult struct {
	CurrentPath string   `json:"currentPath"`
	ParentPath  string   `json:"parentPath"`
	Roots       []string `json:"roots"`
	Items       []FSItem `json:"items"`
}

// --- Unified App Logs & Persistent Task History Models ---

type AppLogEntry struct {
	Sequence int64  `json:"sequence"`
	Time     string `json:"time"`
	Level    string `json:"level"`
	Source   string `json:"source"`
	Message  string `json:"message"`
}

type TaskHistoryItem struct {
	ID               string               `json:"id"`
	Kind             string               `json:"kind"`    // "download" | "custom" | "archive" | "pipeline"
	Trigger          string               `json:"trigger"` // "manual" | "scheduled"
	StartedAt        string               `json:"startedAt"`
	FinishedAt       string               `json:"finishedAt"`
	DurationMs       int64                `json:"durationMs"`
	Status           string               `json:"status"` // "succeeded" | "partial" | "failed" | "cancelled"
	Targets          []string             `json:"targets"`
	NewCount         int                  `json:"newCount"`
	SkippedCount     int                  `json:"skippedCount"`
	FailedCount      int                  `json:"failedCount"`
	Summary          string               `json:"summary"`
	Error            string               `json:"error,omitempty"`
	DownloadedVideos []DownloadedVideo    `json:"downloadedVideos"`
	SkippedVideos    []SkippedVideo       `json:"skippedVideos"`
	FailedDetails    []string             `json:"failedDetails"`
	Steps            []PipelineStepResult `json:"steps,omitempty"`
}

type TaskHistorySummary struct {
	TotalRuns       int    `json:"totalRuns"`
	SuccessRuns     int    `json:"successRuns"`
	PartialRuns     int    `json:"partialRuns"`
	FailedRuns      int    `json:"failedRuns"`
	CancelledRuns   int    `json:"cancelledRuns"`
	TotalDownloaded int    `json:"totalDownloaded"`
	TotalSkipped    int    `json:"totalSkipped"`
	TotalFailed     int    `json:"totalFailed"`
	LastRunAt       string `json:"lastRunAt"`
	LastStatus      string `json:"lastStatus"`
}

type TaskHistoryResponse struct {
	Records []TaskHistoryItem  `json:"records"`
	Summary TaskHistorySummary `json:"summary"`
}
