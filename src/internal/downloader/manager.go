package downloader

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"ytb-dl-tool/internal/config"
	"ytb-dl-tool/internal/domain"
	"ytb-dl-tool/internal/procutil"
	"ytb-dl-tool/internal/workspace"
)

const maxLogs = 2000

var (
	ansiEscapeRe      = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]`)
	youtubeErrRe      = regexp.MustCompile(`^ERROR: \[youtube(?::[^\]]+)?\] ([A-Za-z0-9_-]+): (.+)$`)
	playlistItemRe    = regexp.MustCompile(`^\[download\] Downloading item (\d+) of (\d+)$`)
	destinationLineRe = regexp.MustCompile(`^\[download\] Destination: (.+)$`)
	mergerLineRe      = regexp.MustCompile(`^\[Merger\] Merging formats into "(.+)"$`)
)

var inaccessiblePrefixes = []string{
	"Video unavailable",
	"Private video",
	"This video is unavailable",
	"This video is not available",
	"This video is private",
	"This live event will begin in",
	"This live event has ended",
	"Premieres in",
	"Sign in to confirm your age",
	"Join this channel to get access",
	"This video requires payment to watch",
}

var inaccessibleMarkers = []string{
	"members-only content",
	"available to this channel's members",
	"join this channel to get access",
	"youtube premium",
	"music premium",
	"requires payment",
	"requires purchase",
	"paid content",
	"private video",
	"this video is private",
	"video unavailable",
	"this video is unavailable",
	"this video is not available",
	"not made this video available in your country",
	"not made this video available from your location",
	"not available from your location",
	"geo-restricted",
	"blocked in your country",
	"blocked it in your country on copyright grounds",
	"copyright claim",
	"video has been removed",
	"removed by the uploader",
	"no longer available",
	"account associated with this video has been terminated",
	"inappropriate for some users",
	"age-restricted",
	"live event will begin",
	"premieres in",
	"live stream recording is not available",
	"live event is offline",
}

type ToolResolver interface {
	ResolveBinary(id string) (resolvedPath string, source string, installed bool)
}

type TelemetryProvider func() []domain.TelemetryItem

// BatchSummary captures aggregated results when a download or custom batch finishes.
type BatchSummary struct {
	Kind             string
	StartedAt        time.Time
	FinishedAt       time.Time
	Status           string // "succeeded" | "partial" | "failed" | "cancelled"
	Targets          []string
	NewCount         int
	SkippedCount     int
	FailedCount      int
	DownloadedVideos []domain.DownloadedVideo
	SkippedVideos    []domain.SkippedVideo
	FailedDetails    []string
	Summary          string
	Error            string
}

type Manager struct {
	mu                sync.RWMutex
	cfgMgr            *config.Manager
	tools             ToolResolver
	telemetryProvider TelemetryProvider
	onStateChange     func()
	logSink           func(level, source, message string)
	onBatchComplete   func(BatchSummary)

	revision         int64
	phase            string // "ready" | "running" | "cancelling" | "completed"
	batchKind        string // "download" | "custom"
	tasks            []PlannedTask
	taskStates       map[string]string
	taskErrors       map[string]string
	skippedVideos    map[string][]domain.SkippedVideo
	downloadedVideos map[string][]domain.DownloadedVideo
	triggeredTasks   map[string]bool
	sourceUpdates    map[string]string
	currentTaskID    string
	media            *domain.CurrentMediaProgress
	logs             []domain.LogEntry
	nextLogSeq       int64
	startedAt        time.Time
	elapsedSec       int64
	configErr        string
	lastBatch        BatchSummary

	cancelFn context.CancelFunc
	doneCh   chan struct{}
}

func NewManager(cfgMgr *config.Manager, tools ToolResolver, onStateChange func()) *Manager {
	return &Manager{
		cfgMgr:           cfgMgr,
		tools:            tools,
		onStateChange:    onStateChange,
		phase:            "ready",
		batchKind:        "download",
		taskStates:       map[string]string{},
		taskErrors:       map[string]string{},
		skippedVideos:    map[string][]domain.SkippedVideo{},
		downloadedVideos: map[string][]domain.DownloadedVideo{},
		triggeredTasks:   map[string]bool{},
		sourceUpdates:    map[string]string{},
		nextLogSeq:       1,
	}
}

func (m *Manager) SetTelemetryProvider(fn TelemetryProvider) {
	m.mu.Lock()
	m.telemetryProvider = fn
	m.mu.Unlock()
}

func (m *Manager) SetLogSink(fn func(level, source, message string)) {
	m.mu.Lock()
	m.logSink = fn
	m.mu.Unlock()
}

func (m *Manager) SetOnBatchComplete(fn func(BatchSummary)) {
	m.mu.Lock()
	m.onBatchComplete = fn
	m.mu.Unlock()
}

func (m *Manager) LastBatchSummary() BatchSummary {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.lastBatch
}

func (m *Manager) IsRunning() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.phase == "running" || m.phase == "cancelling"
}

func (m *Manager) Reload() error {
	if m.IsRunning() {
		return errors.New("下载任务运行期间不能重新载入配置")
	}

	rawCfg := m.cfgMgr.GetRawConfig()
	configsDir := m.cfgMgr.ConfigsDir()
	workDir := m.cfgMgr.ResolveWorkDir()
	workspace.MigrateLegacyWorkConfigs(configsDir, workDir)

	cookieFile := m.cfgMgr.ResolveCookieFile()
	if cookieFile != "" {
		if st, err := os.Stat(cookieFile); err != nil || st.IsDir() {
			cookieFile = ""
		}
	}
	outputRoot := m.cfgMgr.ResolveOutputRoot()

	ytdlpExe, _, _ := m.tools.ResolveBinary("yt-dlp")
	if ytdlpExe == "" {
		ytdlpExe = "yt-dlp"
	}
	ffmpegExe, _, ffmpegOK := m.tools.ResolveBinary("ffmpeg")
	if !ffmpegOK {
		ffmpegExe = ""
	}
	nodeExe, _, nodeOK := m.tools.ResolveBinary("node")
	if !nodeOK {
		nodeExe = ""
	}

	doc, policies, err := workspace.LoadRulesDocument(configsDir, m.cfgMgr.ResolveCookieFile())
	var planned []PlannedTask
	var cfgErr string
	if err != nil {
		cfgErr = err.Error()
	} else if strings.TrimSpace(workDir) == "" {
		cfgErr = "尚未配置工作目录 (work_dir)"
	} else {
		planned, err = BuildTasks(PlanOptions{
			ConfigsDir:       configsDir,
			WorkDir:          workDir,
			OutputRoot:       outputRoot,
			CookieFile:       cookieFile,
			ProxyURL:         m.cfgMgr.ResolveProxyURL(),
			YtDlpExecutable:  ytdlpExe,
			FFmpegPath:       ffmpegExe,
			NodePath:         nodeExe,
			Behavior:         rawCfg.Download,
			Sources:          doc.Sources,
			ResolvedPolicies: policies,
		})
		if err != nil {
			cfgErr = err.Error()
		}
	}

	updates := workspace.LoadSourceUpdates(configsDir)

	m.mu.Lock()
	m.tasks = planned
	m.taskStates = make(map[string]string, len(planned))
	m.taskErrors = make(map[string]string, len(planned))
	m.skippedVideos = make(map[string][]domain.SkippedVideo, len(planned))
	m.downloadedVideos = make(map[string][]domain.DownloadedVideo, len(planned))
	for _, t := range planned {
		m.taskStates[t.ID] = "pending"
	}
	m.triggeredTasks = map[string]bool{}
	m.sourceUpdates = updates
	m.currentTaskID = ""
	m.media = nil
	m.phase = "ready"
	m.startedAt = time.Time{}
	m.elapsedSec = 0
	m.configErr = cfgErr
	m.logs = nil
	m.nextLogSeq = 1
	if cfgErr == "" {
		m.appendLogLocked("system", fmt.Sprintf("配置载入完成：共 %d 条下载来源任务。", len(planned)), "", "")
	} else {
		m.appendLogLocked("stderr", cfgErr, "", "")
	}
	m.revision++
	m.mu.Unlock()

	m.notify()
	if cfgErr != "" {
		return errors.New(cfgErr)
	}
	return nil
}

func (m *Manager) Snapshot() domain.DownloadSnapshot {
	m.mu.RLock()
	var telemetryFn TelemetryProvider
	telemetryFn = m.telemetryProvider

	elapsed := m.elapsedSec
	if !m.startedAt.IsZero() {
		elapsed = int64(time.Since(m.startedAt).Seconds())
	}
	today := time.Now().In(time.Local)
	todayDay := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.Local)

	taskViews := make([]domain.DownloadTaskView, 0, len(m.tasks))
	for _, t := range m.tasks {
		st := m.taskStates[t.ID]
		if st == "" {
			st = "pending"
		}
		var lastDatePtr *string
		var intervalPtr *int
		if rawDate, ok := m.sourceUpdates[t.UpdateKey]; ok && rawDate != "" {
			dCopy := rawDate
			lastDatePtr = &dCopy
			if parsed, err := time.ParseInLocation("2006-01-02", rawDate, time.Local); err == nil {
				days := int(todayDay.Sub(parsed).Hours() / 24)
				if days < 0 {
					days = 0
				}
				intervalPtr = &days
			}
		}
		var failPtr *string
		if fe := m.taskErrors[t.ID]; fe != "" {
			c := fe
			failPtr = &c
		}
		skipped := append([]domain.SkippedVideo(nil), m.skippedVideos[t.ID]...)
		if skipped == nil {
			skipped = []domain.SkippedVideo{}
		}
		downloaded := append([]domain.DownloadedVideo(nil), m.downloadedVideos[t.ID]...)
		if downloaded == nil {
			downloaded = []domain.DownloadedVideo{}
		}
		taskViews = append(taskViews, domain.DownloadTaskView{
			ID:                 t.ID,
			Index:              t.Index,
			Name:               t.Name,
			URL:                t.URL,
			OutputDirectory:    t.OutputDirectory,
			OutputTemplate:     t.OutputTemplate,
			ArchivePath:        t.ArchivePath,
			Command:            t.CommandPreview,
			Profile:            t.Profile,
			Incremental:        t.Incremental,
			MatchFilter:        t.MatchFilter,
			LastUpdateDate:     lastDatePtr,
			UpdateIntervalDays: intervalPtr,
			FailureReason:      failPtr,
			SkippedVideos:      skipped,
			DownloadedCount:    len(downloaded),
			DownloadedVideos:   downloaded,
			Status:             st,
		})
	}

	var curPtr *string
	if m.currentTaskID != "" {
		c := m.currentTaskID
		curPtr = &c
	}
	var mediaCopy *domain.CurrentMediaProgress
	if m.media != nil {
		mc := *m.media
		mediaCopy = &mc
	}
	var cfgErrPtr *string
	if m.configErr != "" {
		c := m.configErr
		cfgErrPtr = &c
	}
	logsCopy := append([]domain.LogEntry(nil), m.logs...)
	if logsCopy == nil {
		logsCopy = []domain.LogEntry{}
	}
	rev := m.revision
	phase := m.phase
	m.mu.RUnlock()

	var telemetry []domain.TelemetryItem
	if telemetryFn != nil {
		telemetry = telemetryFn()
	}
	if telemetry == nil {
		telemetry = []domain.TelemetryItem{}
	}

	return domain.DownloadSnapshot{
		Revision:       rev,
		Phase:          phase,
		Tasks:          taskViews,
		CurrentTaskID:  curPtr,
		Media:          mediaCopy,
		ElapsedSeconds: elapsed,
		Logs:           logsCopy,
		Telemetry:      telemetry,
		ConfigError:    cfgErrPtr,
	}
}

// Start launches selected tasks asynchronously; if taskIDs is empty and runAllIfEmpty is true, runs all tasks.
func (m *Manager) Start(taskIDs []string, runAllIfEmpty bool) (domain.DownloadSnapshot, error) {
	ch, err := m.StartWithWait(taskIDs, runAllIfEmpty)
	_ = ch
	if err != nil {
		return domain.DownloadSnapshot{}, err
	}
	return m.Snapshot(), nil
}

// StartWithWait launches a batch and returns a channel closed when the batch finishes (used by Pipeline).
func (m *Manager) StartWithWait(taskIDs []string, runAllIfEmpty bool) (<-chan struct{}, error) {
	m.mu.Lock()
	if m.phase == "running" || m.phase == "cancelling" {
		m.mu.Unlock()
		return nil, errors.New("已有下载批次正在运行")
	}
	if m.configErr != "" {
		errStr := m.configErr
		m.mu.Unlock()
		return nil, fmt.Errorf("配置存在错误：%s", errStr)
	}
	if len(m.tasks) == 0 {
		m.mu.Unlock()
		return nil, errors.New("当前没有可执行的下载来源")
	}

	selectedSet := make(map[string]struct{})
	if len(taskIDs) == 0 && runAllIfEmpty {
		for _, t := range m.tasks {
			selectedSet[t.ID] = struct{}{}
		}
	} else {
		for _, id := range taskIDs {
			selectedSet[id] = struct{}{}
		}
	}
	if len(selectedSet) == 0 {
		m.mu.Unlock()
		return nil, errors.New("请至少选择一个下载来源")
	}

	var selected []PlannedTask
	for _, t := range m.tasks {
		if _, ok := selectedSet[t.ID]; ok {
			selected = append(selected, t)
		}
	}
	if len(selected) == 0 {
		m.mu.Unlock()
		return nil, errors.New("未找到匹配的下载来源 ID")
	}

	_, _, ytdlpOK := m.tools.ResolveBinary("yt-dlp")
	if !ytdlpOK {
		m.mu.Unlock()
		return nil, errors.New("未找到 yt-dlp 可执行程序，请先在「工具链托管」页面一键下载或配置路径")
	}

	for _, t := range m.tasks {
		m.taskStates[t.ID] = "pending"
		m.taskErrors[t.ID] = ""
		m.skippedVideos[t.ID] = nil
		m.downloadedVideos[t.ID] = nil
	}
	m.triggeredTasks = map[string]bool{}
	m.batchKind = "download"
	m.phase = "running"
	m.currentTaskID = ""
	m.media = nil
	m.startedAt = time.Now()
	m.elapsedSec = 0
	ctx, cancel := context.WithCancel(context.Background())
	m.cancelFn = cancel
	done := make(chan struct{})
	m.doneCh = done
	m.appendLogLocked("system", fmt.Sprintf("开始执行下载队列：已选 %d 个来源任务。", len(selected)), "", "")
	m.revision++
	m.mu.Unlock()

	m.emitLog("info", "downloader", fmt.Sprintf("开始执行下载队列：已选 %d 个来源任务", len(selected)))
	m.notify()
	go m.runBatch(ctx, "download", selected, done)
	return done, nil
}

// StartCustom runs an ad-hoc URL download without modifying sources.toml.
func (m *Manager) StartCustom(req domain.CustomDownloadRequest) (domain.DownloadSnapshot, error) {
	m.mu.RLock()
	if m.phase == "running" || m.phase == "cancelling" {
		m.mu.RUnlock()
		return domain.DownloadSnapshot{}, errors.New("已有下载批次正在运行")
	}
	m.mu.RUnlock()

	rawCfg := m.cfgMgr.GetRawConfig()
	configsDir := m.cfgMgr.ConfigsDir()
	workDir := m.cfgMgr.ResolveWorkDir()
	if strings.TrimSpace(workDir) == "" {
		return domain.DownloadSnapshot{}, errors.New("尚未配置工作目录 (work_dir)")
	}

	ytdlpExe, _, ytdlpOK := m.tools.ResolveBinary("yt-dlp")
	if !ytdlpOK {
		return domain.DownloadSnapshot{}, errors.New("未找到 yt-dlp 可执行程序，请先在「工具链托管」页面一键下载或配置路径")
	}
	ffmpegExe, _, ffmpegOK := m.tools.ResolveBinary("ffmpeg")
	if !ffmpegOK {
		ffmpegExe = ""
	}
	nodeExe, _, nodeOK := m.tools.ResolveBinary("node")
	if !nodeOK {
		nodeExe = ""
	}

	cookieFile := m.cfgMgr.ResolveCookieFile()
	if cookieFile != "" {
		if st, err := os.Stat(cookieFile); err != nil || st.IsDir() {
			cookieFile = ""
		}
	}

	_, policies, err := workspace.LoadRulesDocument(configsDir, m.cfgMgr.ResolveCookieFile())
	if err != nil {
		policies = map[string]workspace.ResolvedPolicy{}
	}

	customTask, err := BuildCustomTask(PlanOptions{
		ConfigsDir:       configsDir,
		WorkDir:          workDir,
		OutputRoot:       m.cfgMgr.ResolveOutputRoot(),
		CookieFile:       cookieFile,
		ProxyURL:         m.cfgMgr.ResolveProxyURL(),
		YtDlpExecutable:  ytdlpExe,
		FFmpegPath:       ffmpegExe,
		NodePath:         nodeExe,
		Behavior:         rawCfg.Download,
		ResolvedPolicies: policies,
	}, req)
	if err != nil {
		return domain.DownloadSnapshot{}, err
	}

	m.mu.Lock()
	if m.phase == "running" || m.phase == "cancelling" {
		m.mu.Unlock()
		return domain.DownloadSnapshot{}, errors.New("已有下载批次正在运行")
	}
	m.tasks = []PlannedTask{customTask}
	m.taskStates = map[string]string{customTask.ID: "pending"}
	m.taskErrors = map[string]string{customTask.ID: ""}
	m.skippedVideos = map[string][]domain.SkippedVideo{customTask.ID: nil}
	m.downloadedVideos = map[string][]domain.DownloadedVideo{customTask.ID: nil}
	m.triggeredTasks = map[string]bool{}
	m.batchKind = "custom"
	m.phase = "running"
	m.currentTaskID = ""
	m.media = nil
	m.startedAt = time.Now()
	m.elapsedSec = 0
	ctx, cancel := context.WithCancel(context.Background())
	m.cancelFn = cancel
	done := make(chan struct{})
	m.doneCh = done
	m.appendLogLocked("system", fmt.Sprintf("开始执行自定义下载：%s (%s)", customTask.Name, customTask.URL), customTask.ID, customTask.Name)
	m.revision++
	m.mu.Unlock()

	m.emitLog("info", "downloader", fmt.Sprintf("开始自定义下载：%s (%s)", customTask.Name, customTask.URL))
	m.notify()
	go m.runBatch(ctx, "custom", []PlannedTask{customTask}, done)
	return m.Snapshot(), nil
}

func (m *Manager) Cancel() domain.DownloadSnapshot {
	m.mu.Lock()
	if m.phase != "running" {
		m.mu.Unlock()
		return m.Snapshot()
	}
	m.phase = "cancelling"
	cancel := m.cancelFn
	m.appendLogLocked("system", "正在请求当前 yt-dlp 子进程安全终止…", "", "")
	m.revision++
	m.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	m.notify()
	return m.Snapshot()
}

func (m *Manager) ClearLogs() domain.DownloadSnapshot {
	m.mu.Lock()
	m.logs = nil
	m.revision++
	m.mu.Unlock()
	m.notify()
	return m.Snapshot()
}

func (m *Manager) BatchCounts() (succeeded int, failed int, cancelled int) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, st := range m.taskStates {
		switch st {
		case "succeeded":
			succeeded++
		case "failed":
			failed++
		case "cancelled":
			cancelled++
		}
	}
	return
}

func (m *Manager) runBatch(ctx context.Context, kind string, selected []PlannedTask, done chan struct{}) {
	defer close(done)

	// Re-resolve latest binary paths right before execution in case toolchain was updated or manually copied into ./data/bin
	ytdlpExe, _, _ := m.tools.ResolveBinary("yt-dlp")
	ffmpegExe, _, ffmpegOK := m.tools.ResolveBinary("ffmpeg")
	nodeExe, _, nodeOK := m.tools.ResolveBinary("node")

	for _, task := range selected {
		if ctx.Err() != nil {
			m.markTaskTerminal(task, "cancelled", "任务已取消")
			continue
		}
		argv := append([]string(nil), task.Argv...)
		if ytdlpExe != "" && len(argv) > 0 {
			argv[0] = ytdlpExe
		}
		argv = ensureRuntimeToolArgs(argv, ffmpegExe, ffmpegOK, nodeExe, nodeOK)
		m.runSingleTask(ctx, task, argv)
	}

	// Immediately synchronize local index.csv from newly downloaded .info.json files!
	workDir := m.cfgMgr.ResolveWorkDir()
	outRoot := m.cfgMgr.ResolveOutputRoot()
	archName := m.cfgMgr.GetRawConfig().Download.ArchiveFilename
	if updatedCount, err := workspace.SyncLocalAuthorIndexes(outRoot, archName); err == nil && updatedCount > 0 {
		m.mu.Lock()
		m.appendLogLocked("system", fmt.Sprintf("已同步更新本地 %d 位作者的 index.csv 索引。", updatedCount), "", "")
		m.revision++
		m.mu.Unlock()
	}
	_ = workDir

	finishedAt := time.Now()
	m.mu.Lock()
	batchStartedAt := m.startedAt
	if batchStartedAt.IsZero() {
		batchStartedAt = finishedAt
	}
	if !m.startedAt.IsZero() {
		m.elapsedSec = int64(finishedAt.Sub(m.startedAt).Seconds())
		m.startedAt = time.Time{}
	}
	m.currentTaskID = ""
	m.media = nil
	m.phase = "completed"
	m.cancelFn = nil
	m.appendLogLocked("system", "下载队列批次已结束。", "", "")
	m.revision++

	summary := m.buildBatchSummaryLocked(kind, batchStartedAt, finishedAt, selected)
	m.lastBatch = summary
	onComplete := m.onBatchComplete
	m.mu.Unlock()

	m.emitLog("info", "downloader", summary.Summary)
	m.notify()
	if onComplete != nil {
		onComplete(summary)
	}
}

func (m *Manager) buildBatchSummaryLocked(kind string, startedAt, finishedAt time.Time, selected []PlannedTask) BatchSummary {
	targets := make([]string, 0, len(selected))
	var downloaded []domain.DownloadedVideo
	var skipped []domain.SkippedVideo
	var failedDetails []string
	succCount, failCount, cancCount := 0, 0, 0

	for _, t := range selected {
		targets = append(targets, t.Name)
		downloaded = append(downloaded, m.downloadedVideos[t.ID]...)
		skipped = append(skipped, m.skippedVideos[t.ID]...)
		switch m.taskStates[t.ID] {
		case "succeeded":
			succCount++
		case "failed":
			failCount++
			if errMsg := m.taskErrors[t.ID]; errMsg != "" {
				failedDetails = append(failedDetails, fmt.Sprintf("%s: %s", t.Name, errMsg))
			} else {
				failedDetails = append(failedDetails, t.Name)
			}
		case "cancelled":
			cancCount++
		}
	}

	status := "succeeded"
	if cancCount > 0 && succCount == 0 && failCount == 0 {
		status = "cancelled"
	} else if cancCount > 0 {
		status = "partial"
	} else if failCount > 0 && succCount > 0 {
		status = "partial"
	} else if failCount > 0 {
		status = "failed"
	}

	if downloaded == nil {
		downloaded = []domain.DownloadedVideo{}
	}
	if skipped == nil {
		skipped = []domain.SkippedVideo{}
	}
	if failedDetails == nil {
		failedDetails = []string{}
	}

	summaryText := fmt.Sprintf("下载完成：新增 %d 个视频，跳过 %d 个不可访问视频，成功 %d/%d 个来源",
		len(downloaded), len(skipped), succCount, len(selected))
	if failCount > 0 {
		summaryText = fmt.Sprintf("%s，失败 %d 个来源", summaryText, failCount)
	} else if cancCount > 0 {
		summaryText = fmt.Sprintf("下载已取消：新增 %d 个视频，跳过 %d 个不可访问视频", len(downloaded), len(skipped))
	}

	return BatchSummary{
		Kind:             kind,
		StartedAt:        startedAt,
		FinishedAt:       finishedAt,
		Status:           status,
		Targets:          targets,
		NewCount:         len(downloaded),
		SkippedCount:     len(skipped),
		FailedCount:      failCount,
		DownloadedVideos: downloaded,
		SkippedVideos:    skipped,
		FailedDetails:    failedDetails,
		Summary:          summaryText,
		Error:            strings.Join(failedDetails, "; "),
	}
}

func ensureRuntimeToolArgs(argv []string, ffmpegExe string, ffmpegOK bool, nodeExe string, nodeOK bool) []string {
	hasFFmpeg := false
	hasNode := false
	sepIdx := -1
	for i, a := range argv {
		if a == "--ffmpeg-location" {
			hasFFmpeg = true
		} else if a == "--js-runtimes" {
			hasNode = true
		} else if a == "--" && sepIdx < 0 {
			sepIdx = i
		}
	}
	var inject []string
	if ffmpegOK && ffmpegExe != "" && !hasFFmpeg {
		inject = append(inject, "--ffmpeg-location", ffmpegExe)
	}
	if nodeOK && nodeExe != "" && !hasNode {
		inject = append(inject, "--no-js-runtimes", "--js-runtimes", "node:"+nodeExe)
	}
	if len(inject) == 0 {
		return argv
	}
	if sepIdx >= 0 {
		out := make([]string, 0, len(argv)+len(inject))
		out = append(out, argv[:sepIdx]...)
		out = append(out, inject...)
		out = append(out, argv[sepIdx:]...)
		return out
	}
	return append(argv, inject...)
}

func (m *Manager) runSingleTask(ctx context.Context, task PlannedTask, argv []string) {
	m.mu.Lock()
	m.currentTaskID = task.ID
	m.taskStates[task.ID] = "running"
	m.taskErrors[task.ID] = ""
	m.media = nil
	delete(m.triggeredTasks, task.ID)
	m.appendLogLocked("system", fmt.Sprintf("开始下载：%s (%s)", task.Name, task.URL), task.ID, task.Name)
	m.revision++
	m.mu.Unlock()
	m.notify()

	if err := os.MkdirAll(filepath.Dir(task.ArchivePath), 0o755); err != nil {
		m.markTaskTerminal(task, "failed", fmt.Sprintf("创建输出目录失败：%v", err))
		return
	}

	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = task.WorkingDir
	procutil.HideWindow(cmd)

	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		m.markTaskTerminal(task, "failed", err.Error())
		return
	}
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		m.markTaskTerminal(task, "failed", err.Error())
		return
	}

	if err := cmd.Start(); err != nil {
		m.markTaskTerminal(task, "failed", fmt.Sprintf("无法启动 yt-dlp：%v", err))
		return
	}

	var obsMu sync.Mutex
	var errorLines []string
	var curIndex, curTotal *int

	handleLine := func(stream string, line string) {
		if strings.HasPrefix(line, "ERROR:") {
			obsMu.Lock()
			errorLines = append(errorLines, line)
			obsMu.Unlock()
		}

		if pm := playlistItemRe.FindStringSubmatch(line); len(pm) == 3 {
			if idxVal, e1 := strconv.Atoi(pm[1]); e1 == nil {
				if totVal, e2 := strconv.Atoi(pm[2]); e2 == nil {
					obsMu.Lock()
					curIndex = &idxVal
					curTotal = &totVal
					obsMu.Unlock()
				}
			}
		}

		if prog := parseYtDlpProgress(line); prog != nil {
			m.mu.Lock()
			m.media = prog
			m.triggeredTasks[task.ID] = true
			if prog.MediaID != "" {
				m.recordDownloadedVideoLocked(task.ID, task.Name, prog.MediaID, prog.Title, prog.Filename)
			}
			m.revision++
			m.mu.Unlock()
			m.notify()
			return
		}

		if dm := destinationLineRe.FindStringSubmatch(line); len(dm) == 2 {
			m.mu.Lock()
			m.triggeredTasks[task.ID] = true
			m.updateDownloadedFilenameLocked(task.ID, task.Name, dm[1])
			m.appendLogLocked(stream, line, task.ID, task.Name)
			m.revision++
			m.mu.Unlock()
			m.notify()
			return
		}

		if mm := mergerLineRe.FindStringSubmatch(line); len(mm) == 2 {
			m.mu.Lock()
			m.triggeredTasks[task.ID] = true
			m.updateDownloadedFilenameLocked(task.ID, task.Name, mm[1])
			m.appendLogLocked(stream, line, task.ID, task.Name)
			m.revision++
			m.mu.Unlock()
			m.notify()
			return
		}

		obsMu.Lock()
		pIdx, pTot := curIndex, curTotal
		obsMu.Unlock()
		if skipped := parseSkippedVideo(line, pIdx, pTot); skipped != nil {
			m.mu.Lock()
			existing := m.skippedVideos[task.ID]
			replaced := false
			for i := range existing {
				if (skipped.MediaID != "" && existing[i].MediaID == skipped.MediaID) ||
					(skipped.MediaID == "" && existing[i].Reason == skipped.Reason) {
					existing[i] = *skipped
					replaced = true
					break
				}
			}
			if !replaced {
				m.skippedVideos[task.ID] = append(existing, *skipped)
			}
			m.appendLogLocked(stream, line, task.ID, task.Name)
			m.revision++
			m.mu.Unlock()
			m.notify()
			return
		}

		m.mu.Lock()
		m.appendLogLocked(stream, line, task.ID, task.Name)
		m.revision++
		m.mu.Unlock()
		m.notify()
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		scanLines(stdoutPipe, func(l string) { handleLine("stdout", l) })
	}()
	go func() {
		defer wg.Done()
		scanLines(stderrPipe, func(l string) { handleLine("stderr", l) })
	}()

	wg.Wait()
	waitErr := cmd.Wait()

	if ctx.Err() != nil {
		m.markTaskTerminal(task, "cancelled", "任务已取消")
		return
	}

	if waitErr == nil {
		m.recordSourceUpdateIfTriggered(task)
		m.markTaskTerminal(task, "succeeded", "")
		return
	}

	// Check if non-zero exit was solely due to skipped inaccessible videos.
	// Note: Do NOT require "[download] Finished downloading playlist:" because incremental
	// (--break-on-existing), single videos, or channel tabs may exit early without it.
	obsMu.Lock()
	errs := append([]string(nil), errorLines...)
	obsMu.Unlock()

	if len(errs) > 0 {
		allSkipped := true
		for _, el := range errs {
			if parseSkippedVideo(el, nil, nil) == nil {
				allSkipped = false
				break
			}
		}
		if allSkipped {
			m.recordSourceUpdateIfTriggered(task)
			m.emitLog("warn", "downloader", fmt.Sprintf("来源 %s 跳过 %d 个不可访问视频，任务标记为成功", task.Name, len(errs)))
			m.markTaskTerminal(task, "succeeded", "")
			return
		}
	}

	m.recordSourceUpdateIfTriggered(task)
	errMsg := waitErr.Error()
	if len(errs) > 0 {
		errMsg = strings.Join(errs, "\n")
	}
	m.emitLog("error", "downloader", fmt.Sprintf("来源 %s 下载失败：%s", task.Name, errMsg))
	m.markTaskTerminal(task, "failed", errMsg)
}

func (m *Manager) recordSourceUpdateIfTriggered(task PlannedTask) {
	m.mu.Lock()
	triggered := m.triggeredTasks[task.ID]
	if !triggered {
		m.mu.Unlock()
		return
	}
	todayStr := time.Now().In(time.Local).Format("2006-01-02")
	if m.sourceUpdates[task.UpdateKey] == todayStr {
		m.mu.Unlock()
		return
	}
	m.sourceUpdates[task.UpdateKey] = todayStr
	snapshotUpdates := make(map[string]string, len(m.sourceUpdates))
	for k, v := range m.sourceUpdates {
		snapshotUpdates[k] = v
	}
	m.mu.Unlock()

	configsDir := m.cfgMgr.ConfigsDir()
	if configsDir != "" {
		_ = workspace.SaveSourceUpdates(configsDir, snapshotUpdates)
	}
}

func (m *Manager) markTaskTerminal(task PlannedTask, status string, errMsg string) {
	m.mu.Lock()
	m.taskStates[task.ID] = status
	m.taskErrors[task.ID] = errMsg
	if m.currentTaskID == task.ID {
		m.media = nil
	}
	msg := fmt.Sprintf("任务结束 [%s]：%s", status, task.Name)
	stream := "system"
	if status == "failed" && errMsg != "" {
		stream = "stderr"
		msg = fmt.Sprintf("任务失败：%s — %s", task.Name, errMsg)
	}
	m.appendLogLocked(stream, msg, task.ID, task.Name)
	m.revision++
	m.mu.Unlock()
	m.notify()
}

func (m *Manager) appendLogLocked(stream, message, taskID, sourceName string) {
	m.logs = append(m.logs, domain.LogEntry{
		Sequence:   m.nextLogSeq,
		OccurredAt: time.Now().Format("15:04:05"),
		Stream:     stream,
		TaskID:     taskID,
		SourceName: sourceName,
		Message:    message,
	})
	m.nextLogSeq++
	if len(m.logs) > maxLogs {
		m.logs = append([]domain.LogEntry(nil), m.logs[len(m.logs)-maxLogs:]...)
	}
}

func (m *Manager) recordDownloadedVideoLocked(taskID, sourceName, mediaID, title, filename string) {
	list := m.downloadedVideos[taskID]
	urlStr := ""
	if mediaID != "" {
		urlStr = "https://www.youtube.com/watch?v=" + mediaID
	}
	for i := range list {
		if mediaID != "" && list[i].MediaID == mediaID {
			if title != "" && title != "未知媒体" {
				list[i].Title = title
			}
			if filename != "" {
				list[i].Filename = filename
			}
			return
		}
	}
	m.downloadedVideos[taskID] = append(list, domain.DownloadedVideo{
		MediaID:    mediaID,
		Title:      title,
		URL:        urlStr,
		SourceName: sourceName,
		Filename:   filename,
	})
}

func (m *Manager) updateDownloadedFilenameLocked(taskID, sourceName, filename string) {
	filename = strings.TrimSpace(filename)
	if filename == "" {
		return
	}
	list := m.downloadedVideos[taskID]
	if len(list) > 0 {
		list[len(list)-1].Filename = filename
		return
	}
	base := strings.TrimSuffix(filepath.Base(filename), filepath.Ext(filename))
	m.downloadedVideos[taskID] = append(list, domain.DownloadedVideo{
		MediaID:    base,
		Title:      base,
		SourceName: sourceName,
		Filename:   filename,
	})
}

func (m *Manager) emitLog(level, source, message string) {
	m.mu.RLock()
	sink := m.logSink
	m.mu.RUnlock()
	if sink != nil {
		sink(level, source, message)
	}
}

func (m *Manager) notify() {
	if m.onStateChange != nil {
		m.onStateChange()
	}
}

func scanLines(r io.Reader, onLine func(string)) {
	scanner := bufio.NewScanner(r)
	buf := make([]byte, 0, 64*1024)
	scanner.Buffer(buf, 2*1024*1024)
	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r\n")
		if line != "" {
			onLine(line)
		}
	}
}

func parseYtDlpProgress(line string) *domain.CurrentMediaProgress {
	idx := strings.Index(line, ProgressPrefix)
	if idx < 0 {
		return nil
	}
	payload := line[idx+len(ProgressPrefix):]
	var raw map[string]any
	if err := json.Unmarshal([]byte(payload), &raw); err != nil {
		return nil
	}
	return &domain.CurrentMediaProgress{
		MediaID:         cleanField(raw["media_id"], ""),
		Title:           cleanField(raw["title"], "未知媒体"),
		Filename:        cleanField(raw["filename"], ""),
		Stage:           "下载媒体",
		Percent:         parsePercent(raw["percent"]),
		DownloadedBytes: cleanField(raw["downloaded_bytes"], "—"),
		TotalBytes:      cleanField(raw["total_bytes"], "—"),
		Speed:           cleanField(raw["speed"], "—"),
		ETA:             cleanField(raw["eta"], "—"),
	}
}

func cleanField(v any, fallback string) string {
	if v == nil {
		return fallback
	}
	s := strings.TrimSpace(fmt.Sprintf("%v", v))
	if s == "" || strings.EqualFold(s, "NA") || strings.EqualFold(s, "<nil>") {
		return fallback
	}
	return s
}

func parsePercent(v any) *float64 {
	switch val := v.(type) {
	case float64:
		clamped := max(0.0, min(100.0, val))
		return &clamped
	case string:
		cleaned := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(ansiEscapeRe.ReplaceAllString(val, "")), "%"))
		if f, err := strconv.ParseFloat(cleaned, 64); err == nil {
			clamped := max(0.0, min(100.0, f))
			return &clamped
		}
	}
	return nil
}

func parseSkippedVideo(line string, pIdx, pTot *int) *domain.SkippedVideo {
	var mediaID, reason, videoURL string
	if m := youtubeErrRe.FindStringSubmatch(line); len(m) == 3 {
		mediaID = m[1]
		reason = strings.TrimSpace(m[2])
		videoURL = "https://www.youtube.com/watch?v=" + mediaID
	} else if strings.HasPrefix(line, "ERROR:") {
		reason = strings.TrimSpace(strings.TrimPrefix(line, "ERROR:"))
	} else {
		return nil
	}

	if !isInaccessibleReason(reason) {
		return nil
	}
	var idxCopy, totCopy *int
	if pIdx != nil {
		v := *pIdx
		idxCopy = &v
	}
	if pTot != nil {
		v := *pTot
		totCopy = &v
	}
	return &domain.SkippedVideo{
		MediaID:       mediaID,
		Title:         "",
		URL:           videoURL,
		Reason:        reason,
		PlaylistIndex: idxCopy,
		PlaylistTotal: totCopy,
	}
}

func isInaccessibleReason(reason string) bool {
	lower := strings.ToLower(strings.TrimSpace(reason))
	for _, p := range inaccessiblePrefixes {
		if strings.HasPrefix(lower, strings.ToLower(p)) {
			return true
		}
	}
	for _, marker := range inaccessibleMarkers {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}
