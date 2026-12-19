package archiver

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"ytb-dl-tool/internal/config"
	"ytb-dl-tool/internal/domain"
	"ytb-dl-tool/internal/procutil"
	"ytb-dl-tool/internal/webdav"
	"ytb-dl-tool/internal/workspace"
)

const (
	sampleChunkBytes = 1024 * 1024 // 1 MiB per head/mid/tail sample
	maxArchiveLogs   = 2000
)

var (
	supportedMediaExts = []string{".mkv", ".mp4", ".webm"}
	streamFragmentRe   = regexp.MustCompile(`\.f\d+\.[a-z0-9]+$`)
	invalidPathChars   = `<>:"/\|?*`
)

type ToolResolver interface {
	ResolveBinary(id string) (resolvedPath string, source string, installed bool)
}

// ArchiveBatchSummary captures the outcome of a WebDAV archive execution.
type ArchiveBatchSummary struct {
	StartedAt     time.Time
	FinishedAt    time.Time
	Status        string // "succeeded" | "failed" | "cancelled"
	UploadedCount int
	SyncedAuthors int
	FailedCount   int
	Summary       string
	Error         string
}

type plannedArchiveItem struct {
	domain.ArchiveFileItem
	modifiedUnixNano int64
	localAuthorDir   string
	remoteAuthorDir  string
}

type Manager struct {
	mu            sync.RWMutex
	cfgMgr        *config.Manager
	tools         ToolResolver
	onStateChange func()
	logSink       func(level, source, message string)
	onComplete    func(ArchiveBatchSummary)

	revision      int64
	phase         string
	sourceRoot    string
	remoteRoot    string
	webdavStatus  domain.WebDAVStatus
	items         []plannedArchiveItem
	currentFileID string
	totalBytes    int64
	uploadedBytes int64
	syncedAuthors int
	recordMessage string
	logs          []domain.LogEntry
	nextLogSeq    int64
	errStr        string
	startedAt     time.Time

	cancelFn context.CancelFunc
}

func NewManager(cfgMgr *config.Manager, tools ToolResolver, onStateChange func()) *Manager {
	return &Manager{
		cfgMgr:        cfgMgr,
		tools:         tools,
		onStateChange: onStateChange,
		phase:         "ready",
		nextLogSeq:    1,
	}
}

func (m *Manager) SetLogSink(fn func(level, source, message string)) {
	m.mu.Lock()
	m.logSink = fn
	m.mu.Unlock()
}

func (m *Manager) SetOnComplete(fn func(ArchiveBatchSummary)) {
	m.mu.Lock()
	m.onComplete = fn
	m.mu.Unlock()
}

func (m *Manager) IsRunning() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.phase == "inspecting" || m.phase == "running" || m.phase == "cancelling"
}

func (m *Manager) RefreshWebDAVStatus(ctx context.Context) domain.WebDAVStatus {
	rawCfg := m.cfgMgr.GetRawConfig()
	st := webdav.Probe(ctx, rawCfg.WebDAV)
	m.mu.Lock()
	m.webdavStatus = st
	m.sourceRoot = m.cfgMgr.ResolveOutputRoot()
	m.remoteRoot = st.RemotePath
	m.revision++
	m.mu.Unlock()
	m.notify()
	return st
}

func (m *Manager) Snapshot() domain.ArchiveSnapshot {
	m.mu.RLock()
	defer m.mu.RUnlock()

	srcRoot := m.sourceRoot
	if srcRoot == "" {
		srcRoot = m.cfgMgr.ResolveOutputRoot()
	}
	remRoot := m.remoteRoot
	if remRoot == "" {
		remRoot = m.cfgMgr.GetRawConfig().WebDAV.RemotePath
	}

	files := make([]domain.ArchiveFileItem, 0, len(m.items))
	invalidCount := 0
	readyCount := 0
	for _, it := range m.items {
		files = append(files, it.ArchiveFileItem)
		if it.Status == "invalid" {
			invalidCount++
		} else if it.Status == "ready" {
			readyCount++
		}
	}

	var curPtr *string
	if m.currentFileID != "" {
		c := m.currentFileID
		curPtr = &c
	}
	var errPtr *string
	if m.errStr != "" {
		c := m.errStr
		errPtr = &c
	}
	logsCopy := append([]domain.LogEntry(nil), m.logs...)
	if logsCopy == nil {
		logsCopy = []domain.LogEntry{}
	}

	canStart := m.phase == "planned" && invalidCount == 0 && (readyCount > 0 || m.sourceRoot != "") && m.webdavStatus.Online

	return domain.ArchiveSnapshot{
		Revision:      m.revision,
		Phase:         m.phase,
		SourceRoot:    srcRoot,
		RemoteRoot:    remRoot,
		WebDAV:        m.webdavStatus,
		Extensions:    append([]string(nil), supportedMediaExts...),
		CanStart:      canStart,
		Files:         files,
		CurrentFileID: curPtr,
		TotalBytes:    m.totalBytes,
		UploadedBytes: m.uploadedBytes,
		SyncedAuthors: m.syncedAuthors,
		RecordMessage: m.recordMessage,
		Logs:          logsCopy,
		Error:         errPtr,
	}
}

// Plan inspects local media files (.mkv/.mp4/.webm) and checks WebDAV target reachability.
func (m *Manager) Plan() (domain.ArchiveSnapshot, error) {
	done, err := m.PlanWithWait()
	_ = done
	if err != nil {
		return domain.ArchiveSnapshot{}, err
	}
	return m.Snapshot(), nil
}

func (m *Manager) PlanWithWait() (<-chan struct{}, error) {
	m.mu.Lock()
	if m.phase == "inspecting" || m.phase == "running" || m.phase == "cancelling" {
		m.mu.Unlock()
		return nil, errors.New("归档任务正在运行，无法重复预检")
	}

	srcRoot := m.cfgMgr.ResolveOutputRoot()
	if srcRoot == "" {
		m.mu.Unlock()
		return nil, errors.New("尚未配置下载源视频目录")
	}
	if st, err := os.Stat(srcRoot); err != nil || !st.IsDir() {
		m.mu.Unlock()
		return nil, fmt.Errorf("本地下载视频根目录不存在：%s", srcRoot)
	}

	rawCfg := m.cfgMgr.GetRawConfig()
	normRemote, _ := config.NormalizeFNOSWebDAVPath(rawCfg.WebDAV.RemotePath)

	ctx, cancel := context.WithCancel(context.Background())
	m.cancelFn = cancel
	m.phase = "inspecting"
	m.sourceRoot = srcRoot
	m.remoteRoot = normRemote
	m.items = nil
	m.currentFileID = ""
	m.totalBytes = 0
	m.uploadedBytes = 0
	m.syncedAuthors = 0
	m.recordMessage = "正在检测飞牛 WebDAV 与扫描本地视频元数据…"
	m.errStr = ""
	m.logs = nil
	m.nextLogSeq = 1
	m.appendLogLocked("system", fmt.Sprintf("开始归档预检：%s -> %s%s", srcRoot, rawCfg.WebDAV.URL, normRemote))
	m.revision++
	m.mu.Unlock()
	m.notify()

	done := make(chan struct{})
	go m.inspectWorker(ctx, srcRoot, rawCfg.WebDAV, normRemote, done)
	return done, nil
}

func (m *Manager) Start() (domain.ArchiveSnapshot, error) {
	done, err := m.StartWithWait()
	_ = done
	if err != nil {
		return domain.ArchiveSnapshot{}, err
	}
	return m.Snapshot(), nil
}

func (m *Manager) StartWithWait() (<-chan struct{}, error) {
	m.mu.Lock()
	if m.phase == "inspecting" || m.phase == "running" || m.phase == "cancelling" {
		m.mu.Unlock()
		return nil, errors.New("已有归档任务正在运行")
	}
	if m.phase != "planned" {
		m.mu.Unlock()
		return nil, errors.New("请先执行归档预检")
	}
	if !m.webdavStatus.Online {
		m.mu.Unlock()
		return nil, fmt.Errorf("飞牛 WebDAV 当前不可达：%s", m.webdavStatus.Message)
	}
	for _, it := range m.items {
		if it.Status == "invalid" {
			m.mu.Unlock()
			return nil, errors.New("预检存在阻塞项，请先处理后再开始归档")
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	m.cancelFn = cancel
	m.phase = "running"
	m.startedAt = time.Now()
	m.uploadedBytes = 0
	m.syncedAuthors = 0
	m.errStr = ""
	m.recordMessage = "正在按队列流式上传视频并同步归档记录…"
	startMsg := fmt.Sprintf("开始执行 WebDAV 归档：共 %d 个待归档视频。", len(m.items))
	m.appendLogLocked("system", startMsg)
	m.revision++
	m.mu.Unlock()
	m.emitLog("info", startMsg)
	m.notify()

	done := make(chan struct{})
	go m.executeWorker(ctx, done)
	return done, nil
}

func (m *Manager) Cancel() domain.ArchiveSnapshot {
	m.mu.Lock()
	if m.phase != "inspecting" && m.phase != "running" {
		m.mu.Unlock()
		return m.Snapshot()
	}
	m.phase = "cancelling"
	cancel := m.cancelFn
	m.appendLogLocked("system", "正在安全取消归档任务（已完成归档的视频与记录保留）…")
	m.revision++
	m.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	m.notify()
	return m.Snapshot()
}

func (m *Manager) inspectWorker(ctx context.Context, srcRoot string, wcfg config.WebDAVConfig, normRemote string, done chan struct{}) {
	defer close(done)

	st := webdav.Probe(ctx, wcfg)
	m.mu.Lock()
	m.webdavStatus = st
	if !st.Online {
		m.appendLogLocked("stderr", fmt.Sprintf("WebDAV 状态：%s", st.Message))
	} else {
		m.appendLogLocked("system", fmt.Sprintf("WebDAV 连通正常：%s (%d ms)", st.RemotePath, st.LatencyMs))
	}
	m.revision++
	m.mu.Unlock()
	m.notify()

	discovered, err := scanLocalMediaFiles(srcRoot, normRemote)
	if err != nil {
		m.finishFailed(fmt.Sprintf("扫描本地媒体目录失败：%v", err))
		return
	}

	m.mu.Lock()
	m.items = discovered
	m.revision++
	m.mu.Unlock()
	m.notify()

	ffprobeExe, _, ffprobeOK := m.tools.ResolveBinary("ffprobe")
	seenRemoteDest := make(map[string]int)

	for i := range discovered {
		if ctx.Err() != nil {
			m.finishCancelled("归档预检已取消。")
			return
		}
		m.mu.Lock()
		m.currentFileID = m.items[i].ID
		m.revision++
		m.mu.Unlock()
		m.notify()

		meta, metaErr := extractMediaMetadata(ctx, discovered[i].SourcePath, ffprobeExe, ffprobeOK)
		m.mu.Lock()
		if metaErr != nil {
			m.items[i].Status = "invalid"
			m.items[i].Message = metaErr.Error()
			m.appendLogLocked("stderr", fmt.Sprintf("元数据解析失败：%s — %v", discovered[i].RelativePath, metaErr))
		} else {
			destRemote := path.Join(discovered[i].remoteAuthorDir, meta.Year, meta.Date, meta.VideoID+discovered[i].Extension)
			if prevIdx, dup := seenRemoteDest[destRemote]; dup {
				msg := fmt.Sprintf("多个本地视频映射到同一远端路径：%s", destRemote)
				m.items[prevIdx].Status = "invalid"
				m.items[prevIdx].Message = msg
				m.items[i].Status = "invalid"
				m.items[i].Message = msg
			} else {
				seenRemoteDest[destRemote] = i
				m.items[i].RemotePath = destRemote
				m.items[i].VideoTitle = meta.Title
				m.items[i].VideoID = meta.VideoID
				m.items[i].VideoDate = meta.Date
				m.items[i].VideoYear = meta.Year
				m.items[i].MetadataSource = meta.Source
				m.items[i].Status = "ready"
				m.items[i].Message = fmt.Sprintf("元数据来源：%s", meta.Source)
			}
		}
		m.revision++
		m.mu.Unlock()
		m.notify()
	}

	if ctx.Err() != nil {
		m.finishCancelled("归档预检已取消。")
		return
	}

	m.mu.Lock()
	var total int64
	readyCnt := 0
	invalidCnt := 0
	for _, it := range m.items {
		if it.Status == "ready" {
			total += it.Size
			readyCnt++
		} else if it.Status == "invalid" {
			invalidCnt++
		}
	}
	m.totalBytes = total
	m.currentFileID = ""
	m.phase = "planned"
	m.cancelFn = nil
	if !m.webdavStatus.Online {
		m.recordMessage = fmt.Sprintf("扫描到 %d 个待归档视频，但飞牛 WebDAV 当前离线待机。", readyCnt)
	} else if readyCnt == 0 && invalidCnt == 0 {
		m.recordMessage = "本地没有待归档视频；点击「执行归档」仍可将本地所有作者的 archive.txt 与 index.csv 增量同步到飞牛 WebDAV。"
	} else {
		m.recordMessage = fmt.Sprintf("预检完成：可归档 %d 个视频，阻塞 %d 个。", readyCnt, invalidCnt)
	}
	m.appendLogLocked("system", m.recordMessage)
	m.revision++
	m.mu.Unlock()
	m.notify()
}

func (m *Manager) executeWorker(ctx context.Context, done chan struct{}) {
	defer close(done)

	rawCfg := m.cfgMgr.GetRawConfig()
	cli, err := webdav.NewClient(rawCfg.WebDAV)
	if err != nil {
		m.finishFailed(err.Error())
		return
	}
	normRemote, _ := config.NormalizeFNOSWebDAVPath(rawCfg.WebDAV.RemotePath)

	// 1. Discover all local author directories with archive.txt or index.csv
	allAuthors := discoverLocalAuthorsWithRecords(m.sourceRoot, rawCfg.Download.ArchiveFilename)
	videoAuthors := make(map[string]struct{})
	m.mu.RLock()
	itemsCount := len(m.items)
	for _, it := range m.items {
		if it.Status == "ready" {
			videoAuthors[it.localAuthorDir] = struct{}{}
		}
	}
	m.mu.RUnlock()

	// First sync records for authors that have NO pending videos in this batch
	syncedSet := make(map[string]struct{})
	for _, authorDir := range allAuthors {
		if ctx.Err() != nil {
			m.finishCancelled("归档任务已取消。")
			return
		}
		if _, hasVideo := videoAuthors[authorDir]; hasVideo {
			continue
		}
		rel, rErr := filepath.Rel(m.sourceRoot, authorDir)
		if rErr != nil {
			continue
		}
		remAuthor := path.Join(normRemote, filepath.ToSlash(rel))
		if err := syncAuthorRecordsToWebDAV(ctx, cli, authorDir, remAuthor, rawCfg.Download.ArchiveFilename); err != nil {
			m.finishFailed(fmt.Sprintf("同步作者记录失败 (%s)：%v", rel, err))
			return
		}
		syncedSet[authorDir] = struct{}{}
		m.mu.Lock()
		m.syncedAuthors = len(syncedSet)
		m.revision++
		m.mu.Unlock()
		m.notify()
	}

	var completedBytes int64
	for i := 0; i < itemsCount; i++ {
		if ctx.Err() != nil {
			m.finishCancelled("归档已取消，尚未完成的本地源视频已安全保留。")
			return
		}
		m.mu.RLock()
		item := m.items[i]
		m.mu.RUnlock()
		if item.Status != "ready" {
			continue
		}

		if err := m.archiveSingleItem(ctx, cli, i, item, completedBytes, rawCfg.WebDAV.FullSHA256Verify, rawCfg.Download.ArchiveFilename); err != nil {
			if ctx.Err() != nil || errors.Is(err, context.Canceled) {
				m.finishCancelled("归档已取消，当前本地源视频未删除。")
				return
			}
			m.finishFailed(err.Error())
			return
		}
		completedBytes += item.Size
		syncedSet[item.localAuthorDir] = struct{}{}
		m.mu.Lock()
		m.syncedAuthors = len(syncedSet)
		m.uploadedBytes = completedBytes
		m.revision++
		m.mu.Unlock()
		m.notify()
	}

	m.mu.Lock()
	deletedCnt := 0
	for _, it := range m.items {
		if it.Status == "deleted" {
			deletedCnt++
		}
	}
	m.currentFileID = ""
	m.phase = "completed"
	m.cancelFn = nil
	m.recordMessage = fmt.Sprintf("归档完成：上传并清理 %d 个源视频，同步 %d 位作者记录。", deletedCnt, len(syncedSet))
	m.appendLogLocked("system", m.recordMessage)
	m.revision++

	startedAt := m.startedAt
	if startedAt.IsZero() {
		startedAt = time.Now()
	}
	onComplete := m.onComplete
	summary := ArchiveBatchSummary{
		StartedAt:     startedAt,
		FinishedAt:    time.Now(),
		Status:        "succeeded",
		UploadedCount: deletedCnt,
		SyncedAuthors: len(syncedSet),
		Summary:       m.recordMessage,
	}
	m.mu.Unlock()
	m.emitLog("info", summary.Summary)
	m.notify()
	if onComplete != nil {
		onComplete(summary)
	}
}

func (m *Manager) archiveSingleItem(
	ctx context.Context,
	cli *webdav.Client,
	idx int,
	item plannedArchiveItem,
	baseCompletedBytes int64,
	fullSHA256 bool,
	archiveFilename string,
) error {
	// Verify local source hasn't changed since preflight
	st, err := os.Stat(item.SourcePath)
	if err != nil {
		return fmt.Errorf("读取源视频失败 (%s)：%w", item.RelativePath, err)
	}
	if st.Size() != item.Size || st.ModTime().UnixNano() != item.modifiedUnixNano {
		return fmt.Errorf("源视频在预检后发生变化，请重新预检：%s", item.RelativePath)
	}

	pendingRemote := path.Join(path.Dir(item.RemotePath), "."+path.Base(item.RemotePath)+".ytb-pending")
	_ = cli.Delete(ctx, pendingRemote)

	m.updateItemState(idx, "uploading", "正在流式上传至 WebDAV 临时文件…", 0)
	m.mu.Lock()
	m.appendLogLocked("stdout", fmt.Sprintf("上传开始：%s -> %s", item.RelativePath, item.RemotePath))
	m.mu.Unlock()

	f, err := os.Open(item.SourcePath)
	if err != nil {
		m.updateItemState(idx, "failed", err.Error(), 0)
		return err
	}
	uploadErr := cli.PutStream(ctx, pendingRemote, f, item.Size, func(sent int64) {
		m.mu.Lock()
		m.items[idx].UploadedBytes = sent
		m.uploadedBytes = baseCompletedBytes + sent
		m.revision++
		m.mu.Unlock()
		m.notify()
	})
	_ = f.Close()
	if uploadErr != nil {
		_ = cli.Delete(context.Background(), pendingRemote)
		m.updateItemState(idx, "failed", uploadErr.Error(), 0)
		return fmt.Errorf("WebDAV 上传失败 (%s)：%w", item.RelativePath, uploadErr)
	}

	m.updateItemState(idx, "verifying", "正在校验远端字节长度与分块哈希…", item.Size)
	if err := verifyRemoteUpload(ctx, cli, item.SourcePath, pendingRemote, item.Size, fullSHA256); err != nil {
		_ = cli.Delete(context.Background(), pendingRemote)
		m.updateItemState(idx, "failed", err.Error(), item.Size)
		return fmt.Errorf("远端完整性校验未通过 (%s)：%w", item.RelativePath, err)
	}

	if err := cli.Move(ctx, pendingRemote, item.RemotePath, true); err != nil {
		_ = cli.Delete(context.Background(), pendingRemote)
		m.updateItemState(idx, "failed", err.Error(), item.Size)
		return fmt.Errorf("WebDAV MOVE 原子重命名失败 (%s)：%w", item.RelativePath, err)
	}

	m.updateItemState(idx, "syncing_records", "正在更新本地与远端 archive.txt / index.csv…", item.Size)
	if err := workspace.UpsertLocalIndexRow(item.localAuthorDir, workspace.IndexRow{
		Date:    item.VideoDate,
		Title:   item.VideoTitle,
		VideoID: item.VideoID,
	}); err != nil {
		m.updateItemState(idx, "failed", err.Error(), item.Size)
		return fmt.Errorf("更新本地 index.csv 失败：%w", err)
	}

	if err := syncAuthorRecordsToWebDAV(ctx, cli, item.localAuthorDir, item.remoteAuthorDir, archiveFilename); err != nil {
		m.updateItemState(idx, "failed", err.Error(), item.Size)
		return fmt.Errorf("同步远端记录失败：%w", err)
	}

	// Final check before deleting local video!
	finalRemoteInfo, err := cli.Stat(ctx, item.RemotePath)
	if err != nil || finalRemoteInfo.Size != item.Size {
		m.updateItemState(idx, "failed", "远端正式文件二次核验失败，保留本地源文件", item.Size)
		return fmt.Errorf("远端正式文件核验不一致，已保留本地源视频：%s", item.RelativePath)
	}
	stAfter, err := os.Stat(item.SourcePath)
	if err != nil || stAfter.Size() != item.Size || stAfter.ModTime().UnixNano() != item.modifiedUnixNano {
		m.updateItemState(idx, "failed", "本地源文件发生变化，取消删除", item.Size)
		return fmt.Errorf("本地源文件在归档期间被修改，已中止删除：%s", item.RelativePath)
	}

	if err := os.Remove(item.SourcePath); err != nil {
		m.updateItemState(idx, "failed", err.Error(), item.Size)
		return fmt.Errorf("删除本地已归档视频失败 (%s)：%w", item.RelativePath, err)
	}

	m.updateItemState(idx, "deleted", "已通过校验归档至飞牛 WebDAV 并清理源视频", item.Size)
	m.mu.Lock()
	m.appendLogLocked("stdout", fmt.Sprintf("归档完成并删除本地视频：%s", item.RelativePath))
	m.mu.Unlock()
	return nil
}

func (m *Manager) updateItemState(idx int, status, msg string, uploaded int64) {
	m.mu.Lock()
	m.currentFileID = m.items[idx].ID
	m.items[idx].Status = status
	m.items[idx].Message = msg
	m.items[idx].UploadedBytes = uploaded
	m.revision++
	m.mu.Unlock()
	m.notify()
}

func (m *Manager) finishCancelled(msg string) {
	m.mu.Lock()
	deletedCnt := 0
	for i := range m.items {
		if m.items[i].Status == "deleted" {
			deletedCnt++
		}
		if m.items[i].Status == "inspecting" || m.items[i].Status == "ready" || m.items[i].Status == "uploading" || m.items[i].Status == "verifying" {
			m.items[i].Status = "cancelled"
			m.items[i].Message = "任务已取消"
		}
	}
	m.currentFileID = ""
	m.phase = "cancelled"
	m.cancelFn = nil
	m.recordMessage = msg
	m.appendLogLocked("system", msg)
	m.revision++
	startedAt := m.startedAt
	if startedAt.IsZero() {
		startedAt = time.Now()
	}
	syncedAuthors := m.syncedAuthors
	onComplete := m.onComplete
	m.mu.Unlock()
	m.emitLog("warn", msg)
	m.notify()
	if onComplete != nil {
		onComplete(ArchiveBatchSummary{
			StartedAt:     startedAt,
			FinishedAt:    time.Now(),
			Status:        "cancelled",
			UploadedCount: deletedCnt,
			SyncedAuthors: syncedAuthors,
			Summary:       msg,
		})
	}
}

func (m *Manager) finishFailed(errMsg string) {
	m.mu.Lock()
	deletedCnt := 0
	for _, it := range m.items {
		if it.Status == "deleted" {
			deletedCnt++
		}
	}
	m.currentFileID = ""
	m.phase = "failed"
	m.cancelFn = nil
	m.errStr = errMsg
	m.recordMessage = errMsg
	m.appendLogLocked("stderr", errMsg)
	m.revision++
	startedAt := m.startedAt
	if startedAt.IsZero() {
		startedAt = time.Now()
	}
	syncedAuthors := m.syncedAuthors
	onComplete := m.onComplete
	m.mu.Unlock()
	m.emitLog("error", errMsg)
	m.notify()
	if onComplete != nil {
		onComplete(ArchiveBatchSummary{
			StartedAt:     startedAt,
			FinishedAt:    time.Now(),
			Status:        "failed",
			UploadedCount: deletedCnt,
			SyncedAuthors: syncedAuthors,
			FailedCount:   1,
			Summary:       errMsg,
			Error:         errMsg,
		})
	}
}

func (m *Manager) emitLog(level, msg string) {
	m.mu.RLock()
	sink := m.logSink
	m.mu.RUnlock()
	if sink != nil {
		sink(level, "archiver", msg)
	}
}

func (m *Manager) appendLogLocked(stream, msg string) {
	m.logs = append(m.logs, domain.LogEntry{
		Sequence:   m.nextLogSeq,
		OccurredAt: time.Now().Format("15:04:05"),
		Stream:     stream,
		Message:    msg,
	})
	m.nextLogSeq++
	if len(m.logs) > maxArchiveLogs {
		m.logs = append([]domain.LogEntry(nil), m.logs[len(m.logs)-maxArchiveLogs:]...)
	}
}

func (m *Manager) notify() {
	if m.onStateChange != nil {
		m.onStateChange()
	}
}

func verifyRemoteUpload(ctx context.Context, cli *webdav.Client, localPath, remotePath string, expectedSize int64, fullSHA256 bool) error {
	info, err := cli.Stat(ctx, remotePath)
	if err != nil {
		return err
	}
	if info.Size != expectedSize {
		return fmt.Errorf("远端字节大小不匹配：本地 %d != 远端 %d", expectedSize, info.Size)
	}
	if expectedSize == 0 {
		return errors.New("视频文件大小为 0 字节")
	}

	if fullSHA256 || expectedSize <= 3*sampleChunkBytes {
		localSum, err := hashLocalFile(ctx, localPath)
		if err != nil {
			return err
		}
		rc, err := cli.GetStream(ctx, remotePath)
		if err != nil {
			return err
		}
		defer rc.Close()
		h := sha256.New()
		if _, err := io.Copy(h, rc); err != nil {
			return err
		}
		remoteSum := hex.EncodeToString(h.Sum(nil))
		if localSum != remoteSum {
			return fmt.Errorf("全量 SHA-256 不一致")
		}
		return nil
	}

	// Sample Head (0..1MiB), Middle, and Tail (size-1MiB..size)
	offsets := []int64{
		0,
		(expectedSize / 2) - (sampleChunkBytes / 2),
		expectedSize - sampleChunkBytes,
	}
	lf, err := os.Open(localPath)
	if err != nil {
		return err
	}
	defer lf.Close()

	localBuf := make([]byte, sampleChunkBytes)
	for _, off := range offsets {
		if _, err := lf.Seek(off, io.SeekStart); err != nil {
			return err
		}
		if _, err := io.ReadFull(lf, localBuf); err != nil {
			return err
		}
		localChunkSum := sha256.Sum256(localBuf)

		remoteChunk, err := cli.GetRange(ctx, remotePath, off, sampleChunkBytes)
		if err != nil {
			return err
		}
		if int64(len(remoteChunk)) != sampleChunkBytes {
			return fmt.Errorf("抽样读取长度异常 (offset=%d): %d", off, len(remoteChunk))
		}
		remoteChunkSum := sha256.Sum256(remoteChunk)
		if !bytes.Equal(localChunkSum[:], remoteChunkSum[:]) {
			return fmt.Errorf("分块抽样 SHA-256 校验不一致 (offset=%d)", off)
		}
	}
	return nil
}

func hashLocalFile(ctx context.Context, p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	buf := make([]byte, 1024*1024)
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		n, readErr := f.Read(buf)
		if n > 0 {
			h.Write(buf[:n])
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return "", readErr
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func syncAuthorRecordsToWebDAV(ctx context.Context, cli *webdav.Client, localAuthorDir, remoteAuthorDir, archiveFilename string) error {
	if err := cli.MkdirAll(ctx, remoteAuthorDir); err != nil {
		return err
	}

	// 1. Merge archive.txt
	localArchPath := filepath.Join(localAuthorDir, archiveFilename)
	if localArchBytes, err := os.ReadFile(localArchPath); err == nil && len(bytes.TrimSpace(localArchBytes)) > 0 {
		remoteArchPath := path.Join(remoteAuthorDir, archiveFilename)
		remoteArchBytes, rErr := cli.GetBytes(ctx, remoteArchPath)
		if rErr != nil && !webdav.IsNotFound(rErr) {
			return rErr
		}
		mergedArch := workspace.MergeArchiveBytes(remoteArchBytes, localArchBytes)
		if len(mergedArch) > 0 {
			if err := cli.PutBytesAtomic(ctx, remoteArchPath, mergedArch); err != nil {
				return err
			}
		}
	}

	// 2. Merge index.csv
	localIdxPath := filepath.Join(localAuthorDir, workspace.IndexFilename)
	if localIdxBytes, err := os.ReadFile(localIdxPath); err == nil && len(bytes.TrimSpace(localIdxBytes)) > 0 {
		remoteIdxPath := path.Join(remoteAuthorDir, workspace.IndexFilename)
		remoteIdxBytes, rErr := cli.GetBytes(ctx, remoteIdxPath)
		if rErr != nil && !webdav.IsNotFound(rErr) {
			return rErr
		}
		mergedIdx, mErr := workspace.MergeIndexCSV(remoteIdxBytes, localIdxBytes)
		if mErr != nil {
			return mErr
		}
		if len(mergedIdx) > 0 {
			if err := cli.PutBytesAtomic(ctx, remoteIdxPath, mergedIdx); err != nil {
				return err
			}
		}
	}
	return nil
}

func discoverLocalAuthorsWithRecords(srcRoot, archiveFilename string) []string {
	var out []string
	cats, err := os.ReadDir(srcRoot)
	if err != nil {
		return nil
	}
	for _, cat := range cats {
		if !cat.IsDir() || strings.HasPrefix(cat.Name(), ".") {
			continue
		}
		catPath := filepath.Join(srcRoot, cat.Name())
		authors, err := os.ReadDir(catPath)
		if err != nil {
			continue
		}
		for _, auth := range authors {
			if !auth.IsDir() || strings.HasPrefix(auth.Name(), ".") {
				continue
			}
			authPath := filepath.Join(catPath, auth.Name())
			_, e1 := os.Stat(filepath.Join(authPath, archiveFilename))
			_, e2 := os.Stat(filepath.Join(authPath, workspace.IndexFilename))
			if e1 == nil || e2 == nil {
				out = append(out, authPath)
			}
		}
	}
	sort.Strings(out)
	return out
}

func scanLocalMediaFiles(srcRoot string, remoteRoot string) ([]plannedArchiveItem, error) {
	var found []string
	err := filepath.WalkDir(srcRoot, func(p string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") || d.Name() == "NA" {
				return filepath.SkipDir
			}
			return nil
		}
		if !isCompleteMediaFilename(d.Name()) {
			return nil
		}
		rel, err := filepath.Rel(srcRoot, filepath.Dir(p))
		if err != nil {
			return nil
		}
		parts := strings.Split(filepath.ToSlash(rel), "/")
		// Expect <Category>/<Author>/<Year>/<DateOrDateTitle>
		if len(parts) != 4 {
			return nil
		}
		year := parts[2]
		dateFolder := parts[3]
		if len(year) != 4 || !strings.HasPrefix(dateFolder, year) {
			return nil
		}
		found = append(found, p)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(found, func(i, j int) bool {
		return strings.ToLower(found[i]) < strings.ToLower(found[j])
	})

	items := make([]plannedArchiveItem, 0, len(found))
	for i, full := range found {
		st, err := os.Stat(full)
		if err != nil {
			continue
		}
		rel, err := filepath.Rel(srcRoot, full)
		if err != nil {
			continue
		}
		relPosix := filepath.ToSlash(rel)
		parts := strings.Split(relPosix, "/")
		localAuthor := filepath.Join(srcRoot, parts[0], parts[1])
		remoteAuthor := path.Join(remoteRoot, parts[0], parts[1])
		ext := strings.ToLower(filepath.Ext(full))

		items = append(items, plannedArchiveItem{
			ArchiveFileItem: domain.ArchiveFileItem{
				ID:           fmt.Sprintf("arc-%05d", i+1),
				SourcePath:   full,
				RelativePath: relPosix,
				Extension:    ext,
				Size:         st.Size(),
				Status:       "inspecting",
				Message:      "正在解析视频元数据…",
			},
			modifiedUnixNano: st.ModTime().UnixNano(),
			localAuthorDir:   localAuthor,
			remoteAuthorDir:  remoteAuthor,
		})
	}
	return items, nil
}

func isCompleteMediaFilename(name string) bool {
	lower := strings.ToLower(name)
	if strings.HasPrefix(lower, ".") ||
		strings.HasSuffix(lower, ".part") ||
		strings.HasSuffix(lower, ".ytdl") ||
		strings.HasSuffix(lower, ".temp") ||
		strings.HasSuffix(lower, ".tmp") ||
		strings.HasSuffix(lower, ".ytb-pending") {
		return false
	}
	if streamFragmentRe.MatchString(lower) {
		return false
	}
	for _, ext := range supportedMediaExts {
		if strings.HasSuffix(lower, ext) {
			return true
		}
	}
	return false
}

type extractedMeta struct {
	Title   string
	VideoID string
	Date    string
	Year    string
	Source  string
}

func extractMediaMetadata(ctx context.Context, mediaPath string, ffprobeExe string, ffprobeOK bool) (extractedMeta, error) {
	ext := filepath.Ext(mediaPath)
	stem := strings.TrimSuffix(filepath.Base(mediaPath), ext)
	parentName := filepath.Base(filepath.Dir(mediaPath))

	// 1. Prefer adjacent <stem>.info.json written by yt-dlp
	infoPath := filepath.Join(filepath.Dir(mediaPath), stem+".info.json")
	if raw, err := os.ReadFile(infoPath); err == nil {
		var doc struct {
			ID         string `json:"id"`
			Title      string `json:"title"`
			UploadDate string `json:"upload_date"`
		}
		if json.Unmarshal(raw, &doc) == nil {
			vid := strings.TrimSpace(doc.ID)
			if vid == "" {
				vid = stem
			}
			title := strings.TrimSpace(doc.Title)
			dateStr := strings.TrimSpace(doc.UploadDate)
			if len(dateStr) < 4 {
				dPart, _, _ := strings.Cut(parentName, "_")
				dateStr = strings.TrimSpace(dPart)
			}
			if title != "" && len(dateStr) >= 4 {
				year := dateStr[:4]
				if err := validateSafeComponent(vid, "视频 ID"); err == nil {
					if err := validateSafeComponent(dateStr, "日期"); err == nil {
						return extractedMeta{Title: title, VideoID: vid, Date: dateStr, Year: year, Source: "info_json"}, nil
					}
				}
			}
		}
	}

	// 2. Probe container tags via ffprobe if available
	if ffprobeOK && ffprobeExe != "" {
		probeCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
		cmd := exec.CommandContext(probeCtx, ffprobeExe, "-v", "quiet", "-print_format", "json", "-show_format", mediaPath)
		procutil.HideWindow(cmd)
		out, pErr := cmd.Output()
		cancel()
		if pErr == nil {
			var probeDoc struct {
				Format struct {
					Tags map[string]string `json:"tags"`
				} `json:"format"`
			}
			if json.Unmarshal(out, &probeDoc) == nil && probeDoc.Format.Tags != nil {
				tags := map[string]string{}
				for k, v := range probeDoc.Format.Tags {
					tags[strings.ToUpper(k)] = strings.TrimSpace(v)
				}
				comment := tags["COMMENT"]
				title := tags["TITLE"]
				dateStr := tags["DATE"]
				if comment != "" && title != "" && len(dateStr) >= 4 {
					vid := comment
					if idx := strings.LastIndex(comment, "watch?v="); idx >= 0 {
						vid = strings.TrimSpace(comment[idx+len("watch?v="):])
					}
					year := dateStr[:4]
					if validateSafeComponent(vid, "视频 ID") == nil && validateSafeComponent(dateStr, "日期") == nil {
						return extractedMeta{Title: title, VideoID: vid, Date: dateStr, Year: year, Source: "ffprobe"}, nil
					}
				}
			}
		}
	}

	// 3. Path fallback (<Date>_<Title>/<VideoID>.ext)
	dPart, tPart, hasUnderscore := strings.Cut(parentName, "_")
	dPart = strings.TrimSpace(dPart)
	tPart = strings.TrimSpace(tPart)
	if hasUnderscore && tPart != "" && len(dPart) >= 4 {
		if err := validateSafeComponent(stem, "视频 ID"); err == nil {
			return extractedMeta{Title: tPart, VideoID: stem, Date: dPart, Year: dPart[:4], Source: "path"}, nil
		}
	}

	return extractedMeta{}, errors.New("无法从 info.json、ffprobe 内嵌标签或目录名提取完整视频标题与日期")
}

func validateSafeComponent(val string, label string) error {
	if val == "" || val == "." || val == ".." || strings.HasSuffix(val, " ") || strings.HasSuffix(val, ".") {
		return fmt.Errorf("%s 非法：%q", label, val)
	}
	if strings.ContainsAny(val, invalidPathChars) {
		return fmt.Errorf("%s 包含非法路径字符：%q", label, val)
	}
	for _, r := range val {
		if r < 32 {
			return fmt.Errorf("%s 包含控制字符", label)
		}
	}
	return nil
}
