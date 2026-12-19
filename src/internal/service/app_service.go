package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"ytb-dl-tool/internal/archiver"
	"ytb-dl-tool/internal/config"
	"ytb-dl-tool/internal/domain"
	"ytb-dl-tool/internal/downloader"
	"ytb-dl-tool/internal/gitsync"
	"ytb-dl-tool/internal/logger"
	"ytb-dl-tool/internal/scheduler"
	"ytb-dl-tool/internal/toolchain"
	"ytb-dl-tool/internal/version"
	"ytb-dl-tool/internal/webdav"
	"ytb-dl-tool/internal/workspace"
)

// PathPickerFunc is optionally injected by Desktop Wails entry point; nil in headless Docker/Server mode.
type PathPickerFunc func(kind string, defaultPath string) (string, error)

// EventEmitFunc broadcasts real-time state updates to Wails Events or Web SSE clients.
type EventEmitFunc func(eventName string, data any)

// AppService encapsulates 100% of business logic with zero GUI dependencies.
type AppService struct {
	ctx       context.Context
	mode      string // "desktop" | "server"
	paths     config.PortablePaths
	cfgMgr    *config.Manager
	logMgr    *logger.Manager
	toolMgr   *toolchain.Manager
	dlMgr        *downloader.Manager
	arcMgr       *archiver.Manager
	gitMgr       *gitsync.Manager
	schedMgr     *scheduler.Manager
	historyStore *TaskHistoryStore

	cbMu       sync.RWMutex
	pathPicker PathPickerFunc
	emitter    EventEmitFunc

	webdavCacheMu sync.RWMutex
	cachedWebDAV  domain.WebDAVStatus
	webdavAt      time.Time
}

func NewAppService(mode string, paths config.PortablePaths, cfgMgr *config.Manager, logMgr *logger.Manager) *AppService {
	svc := &AppService{
		ctx:    context.Background(),
		mode:   mode,
		paths:  paths,
		cfgMgr: cfgMgr,
		logMgr: logMgr,
	}

	svc.toolMgr = toolchain.NewManager(cfgMgr, paths.BinDir, func() {
		if svc.toolMgr != nil {
			svc.emit("state:toolchain", svc.toolMgr.Snapshot())
		}
	})
	svc.dlMgr = downloader.NewManager(cfgMgr, svc.toolMgr, func() {
		if svc.dlMgr != nil {
			svc.emit("state:download", svc.dlMgr.Snapshot())
		}
	})
	svc.arcMgr = archiver.NewManager(cfgMgr, svc.toolMgr, func() {
		if svc.arcMgr != nil {
			svc.emit("state:archive", svc.arcMgr.Snapshot())
		}
	})
	svc.gitMgr = gitsync.NewManager(cfgMgr, svc.toolMgr)
	svc.schedMgr = scheduler.NewManager(cfgMgr, svc.dlMgr, svc.arcMgr, svc.gitMgr, svc.toolMgr, func() {
		if svc.schedMgr != nil {
			svc.emit("state:automation", svc.schedMgr.Snapshot())
		}
	})

	svc.historyStore = NewTaskHistoryStore(paths.TaskHistoryFile, cfgMgr.GetRawConfig().TaskHistoryLimit)

	if logMgr != nil {
		logMgr.SetOnEntry(func(entry domain.AppLogEntry) {
			svc.emit("log:entry", entry)
		})
		svc.dlMgr.SetLogSink(logMgr.Append)
		svc.arcMgr.SetLogSink(logMgr.Append)
		svc.schedMgr.SetLogSink(logMgr.Append)
	}

	svc.dlMgr.SetOnBatchComplete(func(summary downloader.BatchSummary) {
		if svc.schedMgr.IsRunning() {
			return
		}
		_ = svc.historyStore.Append(domain.TaskHistoryItem{
			ID:               fmt.Sprintf("%s-%d", summary.Kind, summary.FinishedAt.UnixMilli()),
			Kind:             summary.Kind,
			Trigger:          "manual",
			StartedAt:        summary.StartedAt.Format("2006-01-02 15:04:05"),
			FinishedAt:       summary.FinishedAt.Format("2006-01-02 15:04:05"),
			DurationMs:       summary.FinishedAt.Sub(summary.StartedAt).Milliseconds(),
			Status:           summary.Status,
			Targets:          summary.Targets,
			NewCount:         summary.NewCount,
			SkippedCount:     summary.SkippedCount,
			FailedCount:      summary.FailedCount,
			Summary:          summary.Summary,
			Error:            summary.Error,
			DownloadedVideos: summary.DownloadedVideos,
			SkippedVideos:    summary.SkippedVideos,
			FailedDetails:    summary.FailedDetails,
		})
		svc.emit("state:history", svc.historyStore.GetResponse())
	})

	svc.arcMgr.SetOnComplete(func(summary archiver.ArchiveBatchSummary) {
		if svc.schedMgr.IsRunning() {
			return
		}
		_ = svc.historyStore.Append(domain.TaskHistoryItem{
			ID:         fmt.Sprintf("archive-%d", summary.FinishedAt.UnixMilli()),
			Kind:       "archive",
			Trigger:    "manual",
			StartedAt:  summary.StartedAt.Format("2006-01-02 15:04:05"),
			FinishedAt: summary.FinishedAt.Format("2006-01-02 15:04:05"),
			DurationMs: summary.FinishedAt.Sub(summary.StartedAt).Milliseconds(),
			Status:     summary.Status,
			Targets:    []string{"WebDAV 归档"},
			NewCount:   summary.UploadedCount,
			FailedCount: summary.FailedCount,
			Summary:    summary.Summary,
			Error:      summary.Error,
		})
		svc.emit("state:history", svc.historyStore.GetResponse())
	})

	svc.schedMgr.SetOnPipelineComplete(func(summary scheduler.PipelineCompleteSummary) {
		item := domain.TaskHistoryItem{
			ID:         summary.ID,
			Kind:       "pipeline",
			Trigger:    summary.Trigger,
			StartedAt:  summary.StartedAt.Format("2006-01-02 15:04:05"),
			FinishedAt: summary.FinishedAt.Format("2006-01-02 15:04:05"),
			DurationMs: summary.FinishedAt.Sub(summary.StartedAt).Milliseconds(),
			Status:     summary.Status,
			Targets:    []string{"自动化流水线"},
			Steps:      summary.Steps,
			Summary:    fmt.Sprintf("流水线执行结束 (%s)", summary.Status),
		}
		if summary.HasDownload {
			item.Targets = summary.Download.Targets
			item.NewCount = summary.Download.NewCount
			item.SkippedCount = summary.Download.SkippedCount
			item.FailedCount = summary.Download.FailedCount
			item.DownloadedVideos = summary.Download.DownloadedVideos
			item.SkippedVideos = summary.Download.SkippedVideos
			item.FailedDetails = summary.Download.FailedDetails
			item.Error = summary.Download.Error
			item.Summary = summary.Download.Summary
		}
		_ = svc.historyStore.Append(item)
		svc.emit("state:history", svc.historyStore.GetResponse())
	})

	svc.toolMgr.SetBusyChecker(func() bool {
		return svc.dlMgr.IsRunning() || svc.arcMgr.IsRunning() || svc.schedMgr.IsRunning()
	})
	svc.dlMgr.SetTelemetryProvider(svc.buildTelemetryStrip)
	_ = svc.dlMgr.Reload()

	// Asynchronous non-blocking WebDAV health probe on boot (never blocks startup!)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		st := svc.arcMgr.RefreshWebDAVStatus(ctx)
		svc.webdavCacheMu.Lock()
		svc.cachedWebDAV = st
		svc.webdavAt = time.Now()
		svc.webdavCacheMu.Unlock()
		svc.emit("state:download", svc.dlMgr.Snapshot())
	}()

	return svc
}

func (s *AppService) SetContext(ctx context.Context) {
	s.ctx = ctx
}

func (s *AppService) SetPathPicker(fn PathPickerFunc) {
	s.cbMu.Lock()
	s.pathPicker = fn
	s.cbMu.Unlock()
}

func (s *AppService) SetEventEmitter(fn EventEmitFunc) {
	s.cbMu.Lock()
	s.emitter = fn
	s.cbMu.Unlock()
}

func (s *AppService) Shutdown() {
	s.schedMgr.Close()
	s.dlMgr.Cancel()
	s.arcMgr.Cancel()
	_ = s.logMgr.Close()
}

// --- System & Base Config RPCs ---

func (s *AppService) GetSystemInfo() domain.SystemInfo {
	raw := s.cfgMgr.GetRawConfig()
	return domain.SystemInfo{
		Version:     version.Version,
		AppName:     version.AppName,
		DisplayName: version.DisplayName,
		Mode:        s.mode,
		OS:          runtime.GOOS,
		Arch:        runtime.GOARCH,
		GoVersion:   runtime.Version(),
		Paths:       s.paths,
		WorkDir:     s.cfgMgr.ResolveWorkDir(),
		ServerPort:  raw.ServerPort,
	}
}

func (s *AppService) GetConfig() config.BaseConfig {
	return s.cfgMgr.GetConfig()
}

func (s *AppService) UpdateConfig(next config.BaseConfig) (config.BaseConfig, error) {
	if s.dlMgr.IsRunning() || s.arcMgr.IsRunning() || s.schedMgr.IsRunning() {
		// Allow pure UI theme/language switches even while tasks run
		curRaw := s.cfgMgr.GetRawConfig()
		curRaw.Language = next.Language
		curRaw.Theme = next.Theme
		if next.WorkDir != curRaw.WorkDir {
			return config.BaseConfig{}, errors.New("后台任务运行期间不能修改核心路径配置")
		}
	}

	saved, err := s.cfgMgr.UpdateConfig(next)
	if err != nil {
		return config.BaseConfig{}, err
	}
	raw := s.cfgMgr.GetRawConfig()
	s.logMgr.UpdatePolicy(raw.LogLevel, raw.LogRetentionDays)
	_ = s.historyStore.UpdateLimit(raw.TaskHistoryLimit)
	if !s.dlMgr.IsRunning() {
		_ = s.dlMgr.Reload()
	}

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		st := s.arcMgr.RefreshWebDAVStatus(ctx)
		s.webdavCacheMu.Lock()
		s.cachedWebDAV = st
		s.webdavAt = time.Now()
		s.webdavCacheMu.Unlock()
	}()

	s.emit("state:history", s.historyStore.GetResponse())
	s.emit("state:automation", s.schedMgr.Snapshot())
	return saved, nil
}

// --- Download & Filter Rules (./data/configs/{sources.toml, keywords/*.toml, yt-dlp.conf}) RPCs ---

func (s *AppService) GetWorkspaceRules() (domain.WorkspaceRulesDocument, error) {
	workspace.MigrateLegacyWorkConfigs(s.cfgMgr.ConfigsDir(), s.cfgMgr.ResolveWorkDir())
	doc, _, err := workspace.LoadRulesDocument(s.cfgMgr.ConfigsDir(), s.cfgMgr.ResolveCookieFile())
	return doc, err
}

func (s *AppService) ValidateWorkspaceRules(payload domain.WorkspaceRulesPayload) error {
	_, err := workspace.ValidateRulesPayload(payload)
	return err
}

func (s *AppService) SaveWorkspaceRules(payload domain.WorkspaceRulesPayload) (domain.WorkspaceRulesDocument, error) {
	if s.dlMgr.IsRunning() {
		return domain.WorkspaceRulesDocument{}, errors.New("下载运行期间不能保存订阅规则")
	}
	doc, err := workspace.SaveRulesPayload(s.cfgMgr.ConfigsDir(), s.cfgMgr.ResolveCookieFile(), payload)
	if err != nil {
		return domain.WorkspaceRulesDocument{}, err
	}
	_ = s.dlMgr.Reload()
	return doc, nil
}

// --- Download Workbench RPCs ---

func (s *AppService) GetDownloadSnapshot() domain.DownloadSnapshot {
	return s.dlMgr.Snapshot()
}

func (s *AppService) ReloadDownloads() (domain.DownloadSnapshot, error) {
	err := s.dlMgr.Reload()
	return s.dlMgr.Snapshot(), err
}

func (s *AppService) StartDownload(taskIDs []string) (domain.DownloadSnapshot, error) {
	if s.arcMgr.IsRunning() {
		return domain.DownloadSnapshot{}, errors.New("归档上传运行期间不能开始下载")
	}
	return s.dlMgr.Start(taskIDs, false)
}

func (s *AppService) StartCustomDownload(req domain.CustomDownloadRequest) (domain.DownloadSnapshot, error) {
	if s.arcMgr.IsRunning() {
		return domain.DownloadSnapshot{}, errors.New("归档上传运行期间不能开始下载")
	}
	return s.dlMgr.StartCustom(req)
}

// --- Task History & Unified App Logs RPCs ---

func (s *AppService) GetTaskHistory() domain.TaskHistoryResponse {
	return s.historyStore.GetResponse()
}

func (s *AppService) DeleteTaskHistory(id string) error {
	if err := s.historyStore.Delete(id); err != nil {
		return err
	}
	s.emit("state:history", s.historyStore.GetResponse())
	return nil
}

func (s *AppService) ClearTaskHistory() error {
	if err := s.historyStore.Clear(); err != nil {
		return err
	}
	s.emit("state:history", s.historyStore.GetResponse())
	return nil
}

func (s *AppService) GetAppLogs() []domain.AppLogEntry {
	if s.logMgr == nil {
		return []domain.AppLogEntry{}
	}
	return s.logMgr.GetEntries()
}

func (s *AppService) ClearAppLogs() error {
	if s.logMgr != nil {
		s.logMgr.ClearEntries()
	}
	return nil
}

func (s *AppService) CancelDownload() domain.DownloadSnapshot {
	return s.dlMgr.Cancel()
}

func (s *AppService) ClearDownloadLogs() domain.DownloadSnapshot {
	return s.dlMgr.ClearLogs()
}

// --- WebDAV, Proxy & Archive RPCs ---

func (s *AppService) TestProxy(cfg config.ProxyConfig) (string, error) {
	norm := config.NormalizeProxyURL(cfg.URL)
	if norm == "" {
		return "", errors.New("请先填写代理服务器地址（如 http://127.0.0.1:7890）")
	}
	pu, err := url.Parse(norm)
	if err != nil {
		return "", fmt.Errorf("代理地址格式无效：%w", err)
	}
	cli := &http.Client{
		Transport: &http.Transport{Proxy: http.ProxyURL(pu)},
		Timeout:   8 * time.Second,
	}
	t0 := time.Now()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodHead, "https://www.youtube.com/generate_204", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "ytb-dl-tool/2.0")
	resp, err := cli.Do(req)
	if err != nil {
		return "", fmt.Errorf("通过代理 (%s) 访问 YouTube 失败：%w", norm, err)
	}
	defer resp.Body.Close()
	ms := time.Since(t0).Milliseconds()
	return fmt.Sprintf("代理连通成功：%s -> YouTube (HTTP %d, %d ms)", norm, resp.StatusCode, ms), nil
}

func (s *AppService) TestWebDAV(cfg config.WebDAVConfig) domain.WebDAVStatus {
	if cfg.Password == config.SecretMask {
		cfg.Password = s.cfgMgr.GetRawConfig().WebDAV.Password
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	st := webdav.Probe(ctx, cfg)
	s.webdavCacheMu.Lock()
	s.cachedWebDAV = st
	s.webdavAt = time.Now()
	s.webdavCacheMu.Unlock()
	return st
}

func (s *AppService) GetArchiveSnapshot() domain.ArchiveSnapshot {
	return s.arcMgr.Snapshot()
}

func (s *AppService) PlanArchive() (domain.ArchiveSnapshot, error) {
	if s.dlMgr.IsRunning() {
		return domain.ArchiveSnapshot{}, errors.New("下载队列运行期间不能启动归档预检")
	}
	return s.arcMgr.Plan()
}

func (s *AppService) StartArchive() (domain.ArchiveSnapshot, error) {
	if s.dlMgr.IsRunning() {
		return domain.ArchiveSnapshot{}, errors.New("下载队列运行期间不能执行归档")
	}
	return s.arcMgr.Start()
}

func (s *AppService) CancelArchive() domain.ArchiveSnapshot {
	return s.arcMgr.Cancel()
}

// --- Hygiene / Noise Cleanup RPCs ---

func (s *AppService) ScanNoise(includeRemote bool) (domain.HygieneReport, error) {
	if s.dlMgr.IsRunning() || s.arcMgr.IsRunning() {
		return domain.HygieneReport{}, errors.New("请等待当前下载或归档任务结束后再扫描噪音")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return archiver.ScanHygiene(ctx, s.cfgMgr, includeRemote)
}

func (s *AppService) CleanNoise(selectedIDs []string, includeRemote bool) (domain.HygieneCleanResult, error) {
	if s.dlMgr.IsRunning() || s.arcMgr.IsRunning() {
		return domain.HygieneCleanResult{}, errors.New("下载或归档运行期间不能执行清理")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	return archiver.CleanHygieneItems(ctx, s.cfgMgr, selectedIDs, includeRemote)
}

// --- Git Sync RPCs ---

func (s *AppService) GetGitStatus() domain.GitStatusSnapshot {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return s.gitMgr.Status(ctx)
}

func (s *AppService) TestGitConnection() (string, error) {
	return s.gitMgr.TestConnection(context.Background())
}

func (s *AppService) TestGitConfig(cfg config.GitSyncConfig) (string, error) {
	return s.gitMgr.TestConnectionWithConfig(context.Background(), cfg)
}

func (s *AppService) SyncGitNow(customMessage string) (domain.GitSyncResult, error) {
	if s.dlMgr.IsRunning() || s.arcMgr.IsRunning() {
		return domain.GitSyncResult{}, errors.New("请等待下载或归档完成后再同步 Git 仓库")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	return s.gitMgr.Sync(ctx, customMessage)
}

func (s *AppService) GetGitFileDetail(relPath string) (domain.GitFileDetail, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return s.gitMgr.FileDetail(ctx, relPath)
}

// --- Toolchain RPCs ---

type SetToolPathRequest struct {
	ToolID string `json:"toolId"`
	Path   string `json:"path"`
}

func (s *AppService) SetToolCustomPath(req SetToolPathRequest) (domain.ToolchainSnapshot, error) {
	if s.dlMgr.IsRunning() || s.arcMgr.IsRunning() {
		return domain.ToolchainSnapshot{}, errors.New("任务运行期间不能切换工具路径")
	}
	cfg := s.cfgMgr.GetConfig()
	cleaned := strings.TrimSpace(req.Path)
	switch req.ToolID {
	case "yt-dlp":
		cfg.Toolchain.YtDlpPath = cleaned
	case "ffmpeg":
		cfg.Toolchain.FFmpegPath = cleaned
	case "ffprobe":
		cfg.Toolchain.FFprobePath = cleaned
	case "node":
		cfg.Toolchain.NodePath = cleaned
	case "git":
		cfg.Toolchain.GitPath = cleaned
	default:
		return domain.ToolchainSnapshot{}, fmt.Errorf("未知工具 ID：%s", req.ToolID)
	}
	if _, err := s.cfgMgr.UpdateConfig(cfg); err != nil {
		return domain.ToolchainSnapshot{}, err
	}
	_ = s.dlMgr.Reload()
	return s.toolMgr.Snapshot(), nil
}

func (s *AppService) GetToolchainSnapshot() domain.ToolchainSnapshot {
	return s.toolMgr.Snapshot()
}

func (s *AppService) CheckToolchainUpdates() (domain.ToolchainSnapshot, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return s.toolMgr.CheckUpdates(ctx)
}

func (s *AppService) InstallOrUpdateTool(toolID string) (domain.ToolchainSnapshot, error) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
		defer cancel()
		_, _ = s.toolMgr.InstallOrUpdate(ctx, toolID)
		if !s.dlMgr.IsRunning() {
			_ = s.dlMgr.Reload()
		}
	}()
	time.Sleep(60 * time.Millisecond)
	return s.toolMgr.Snapshot(), nil
}

func (s *AppService) InstallAllTools() (domain.ToolchainSnapshot, error) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()
		_, _ = s.toolMgr.InstallOrUpdateAll(ctx)
		if !s.dlMgr.IsRunning() {
			_ = s.dlMgr.Reload()
		}
	}()
	time.Sleep(60 * time.Millisecond)
	return s.toolMgr.Snapshot(), nil
}

func (s *AppService) ImportToolsFromDirectory(dirPath string) (int, error) {
	n, err := s.toolMgr.ImportFromDirectory(dirPath)
	if err == nil && !s.dlMgr.IsRunning() {
		_ = s.dlMgr.Reload()
	}
	return n, err
}

// --- Automation & Pipeline RPCs ---

func (s *AppService) GetAutomationSnapshot() domain.AutomationSnapshot {
	return s.schedMgr.Snapshot()
}

func (s *AppService) TriggerPipelineNow() (domain.AutomationSnapshot, error) {
	return s.schedMgr.TriggerNow()
}

func (s *AppService) CancelPipeline() domain.AutomationSnapshot {
	return s.schedMgr.CancelCurrent()
}

// --- Path Selection & Server Directory Browser RPCs ---

type ChoosePathRequest struct {
	Kind        string `json:"kind"` // "directory" | "file"
	CurrentPath string `json:"currentPath"`
}

func (s *AppService) ChooseNativePath(req ChoosePathRequest) (string, error) {
	s.cbMu.RLock()
	picker := s.pathPicker
	s.cbMu.RUnlock()
	if picker == nil {
		return "", errors.New("UNSUPPORTED_IN_SERVER_MODE")
	}
	return picker(req.Kind, req.CurrentPath)
}

func (s *AppService) BrowseServerFS(targetPath string) (domain.FSBrowseResult, error) {
	roots := discoverFSRoots()
	cur := strings.TrimSpace(targetPath)
	if cur == "" {
		cur = s.cfgMgr.ResolveWorkDir()
	}
	if cur == "" && len(roots) > 0 {
		cur = roots[0]
	}
	absCur, err := filepath.Abs(cur)
	if err == nil {
		cur = absCur
	}
	if st, err := os.Stat(cur); err != nil {
		cur = filepath.Dir(cur)
	} else if !st.IsDir() {
		cur = filepath.Dir(cur)
	}

	entries, err := os.ReadDir(cur)
	if err != nil {
		return domain.FSBrowseResult{}, fmt.Errorf("无法读取目录 %s：%w", cur, err)
	}
	items := make([]domain.FSItem, 0, len(entries))
	for _, e := range entries {
		info, _ := e.Info()
		var sz int64
		if info != nil && !e.IsDir() {
			sz = info.Size()
		}
		items = append(items, domain.FSItem{
			Name:  e.Name(),
			Path:  filepath.Join(cur, e.Name()),
			IsDir: e.IsDir(),
			Size:  sz,
		})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].IsDir != items[j].IsDir {
			return items[i].IsDir
		}
		return strings.ToLower(items[i].Name) < strings.ToLower(items[j].Name)
	})

	parent := filepath.Dir(cur)
	if parent == cur {
		parent = ""
	}
	return domain.FSBrowseResult{
		CurrentPath: cur,
		ParentPath:  parent,
		Roots:       roots,
		Items:       items,
	}, nil
}

// --- Internal Helpers ---

func (s *AppService) buildTelemetryStrip() []domain.TelemetryItem {
	ytPath, _, ytOK := s.toolMgr.ResolveBinary("yt-dlp")
	ytItem := domain.TelemetryItem{
		ID:     "yt-dlp",
		Label:  "yt-dlp",
		Value:  "MISSING",
		Detail: "未检测到可执行文件",
		Status: "error",
	}
	if ytOK {
		ytItem.Value = "READY"
		ytItem.Detail = ytPath
		ytItem.Status = "ready"
	}

	cookiePath := s.cfgMgr.ResolveCookieFile()
	cookieItem := domain.TelemetryItem{
		ID:     "cookie",
		Label:  "Cookie",
		Value:  "ANON",
		Detail: "匿名模式",
		Status: "standby",
	}
	if cookiePath != "" {
		if st, err := os.Stat(cookiePath); err == nil && !st.IsDir() {
			cookieItem.Value = "MOUNTED"
			cookieItem.Detail = cookiePath
			cookieItem.Status = "ready"
		} else {
			cookieItem.Value = "MISSING"
			cookieItem.Detail = cookiePath
			cookieItem.Status = "warning"
		}
	}

	s.webdavCacheMu.RLock()
	wdSt := s.cachedWebDAV
	wdAge := time.Since(s.webdavAt)
	s.webdavCacheMu.RUnlock()

	if wdAge > 30*time.Second {
		go func() {
			s.webdavCacheMu.Lock()
			if time.Since(s.webdavAt) <= 30*time.Second {
				s.webdavCacheMu.Unlock()
				return
			}
			s.webdavAt = time.Now()
			s.webdavCacheMu.Unlock()

			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			fresh := webdav.Probe(ctx, s.cfgMgr.GetRawConfig().WebDAV)
			s.webdavCacheMu.Lock()
			s.cachedWebDAV = fresh
			s.webdavAt = time.Now()
			s.webdavCacheMu.Unlock()
		}()
	}

	wdVal := "STANDBY"
	if wdSt.Online {
		wdVal = "ONLINE"
	} else if wdSt.Status == "error" {
		wdVal = "FAULT"
	}
	wdItem := domain.TelemetryItem{
		ID:     "webdav",
		Label:  "WebDAV",
		Value:  wdVal,
		Detail: wdSt.Message,
		Status: nonEmpty(wdSt.Status, "standby"),
	}

	workDir := s.cfgMgr.ResolveWorkDir()
	workItem := domain.TelemetryItem{
		ID:     "workdir",
		Label:  "Work Repo",
		Value:  "UNSET",
		Detail: "未配置工作目录",
		Status: "error",
	}
	if workDir != "" {
		if st, err := os.Stat(workDir); err == nil && st.IsDir() {
			workItem.Value = "READY"
			workItem.Detail = workDir
			workItem.Status = "ready"
		} else {
			workItem.Value = "MISSING"
			workItem.Detail = workDir
			workItem.Status = "error"
		}
	}

	return []domain.TelemetryItem{ytItem, cookieItem, wdItem, workItem}
}

func (s *AppService) emit(event string, data any) {
	s.cbMu.RLock()
	fn := s.emitter
	s.cbMu.RUnlock()
	if fn != nil {
		fn(event, data)
	}
}

func discoverFSRoots() []string {
	if runtime.GOOS == "windows" {
		var drives []string
		for ch := 'C'; ch <= 'Z'; ch++ {
			root := fmt.Sprintf("%c:\\", ch)
			if _, err := os.Stat(root); err == nil {
				drives = append(drives, root)
			}
		}
		return drives
	}
	candidates := []string{"/", "/work", "/app/data", "/mnt", "/media"}
	var roots []string
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && st.IsDir() {
			roots = append(roots, c)
		}
	}
	return roots
}

func nonEmpty(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}
