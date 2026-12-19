package scheduler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"ytb-dl-tool/internal/archiver"
	"ytb-dl-tool/internal/config"
	"ytb-dl-tool/internal/domain"
	"ytb-dl-tool/internal/downloader"
	"ytb-dl-tool/internal/gitsync"
	"ytb-dl-tool/internal/toolchain"
	"ytb-dl-tool/internal/webdav"
	"ytb-dl-tool/internal/workspace"
)

const maxHistoryRuns = 30

// PipelineCompleteSummary carries the full outcome of a finished automation pipeline run.
type PipelineCompleteSummary struct {
	ID          string
	Trigger     string
	StartedAt   time.Time
	FinishedAt  time.Time
	Status      string
	Steps       []domain.PipelineStepResult
	Download    downloader.BatchSummary
	HasDownload bool
}

type Manager struct {
	mu                 sync.RWMutex
	cfgMgr             *config.Manager
	dlMgr              *downloader.Manager
	arcMgr             *archiver.Manager
	gitMgr             *gitsync.Manager
	toolMgr            *toolchain.Manager
	onStateChange      func()
	logSink            func(level, source, message string)
	onPipelineComplete func(PipelineCompleteSummary)

	revision      int64
	running       bool
	currentRun    *domain.PipelineRunRecord
	history       []domain.PipelineRunRecord
	lastMinuteKey string

	cancelRun context.CancelFunc
	stopCh    chan struct{}
	closed    bool
}

func (m *Manager) SetLogSink(fn func(level, source, message string)) {
	m.mu.Lock()
	m.logSink = fn
	m.mu.Unlock()
}

func (m *Manager) SetOnPipelineComplete(fn func(PipelineCompleteSummary)) {
	m.mu.Lock()
	m.onPipelineComplete = fn
	m.mu.Unlock()
}

func NewManager(
	cfgMgr *config.Manager,
	dlMgr *downloader.Manager,
	arcMgr *archiver.Manager,
	gitMgr *gitsync.Manager,
	toolMgr *toolchain.Manager,
	onStateChange func(),
) *Manager {
	m := &Manager{
		cfgMgr:        cfgMgr,
		dlMgr:         dlMgr,
		arcMgr:        arcMgr,
		gitMgr:        gitMgr,
		toolMgr:       toolMgr,
		onStateChange: onStateChange,
		stopCh:        make(chan struct{}),
	}
	go m.cronLoop()
	return m
}

func (m *Manager) IsRunning() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.running
}

func (m *Manager) Snapshot() domain.AutomationSnapshot {
	schedCfg := m.cfgMgr.GetRawConfig().Schedule
	effCron, err := BuildEffectiveCron(schedCfg)
	var nextRuns []string
	if err == nil {
		if parsed, pErr := ParseCron(effCron); pErr == nil {
			for _, t := range parsed.NextRuns(time.Now().In(time.Local), 3) {
				nextRuns = append(nextRuns, t.Format("2006-01-02 15:04"))
			}
		}
	}
	if nextRuns == nil {
		nextRuns = []string{}
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	var curCopy *domain.PipelineRunRecord
	if m.currentRun != nil {
		cp := *m.currentRun
		cp.Steps = append([]domain.PipelineStepResult(nil), m.currentRun.Steps...)
		curCopy = &cp
	}
	histCopy := make([]domain.PipelineRunRecord, len(m.history))
	for i, h := range m.history {
		cp := h
		cp.Steps = append([]domain.PipelineStepResult(nil), h.Steps...)
		histCopy[i] = cp
	}

	return domain.AutomationSnapshot{
		Revision:      m.revision,
		Enabled:       schedCfg.Enabled,
		EffectiveCron: effCron,
		NextRuns:      nextRuns,
		Running:       m.running,
		CurrentRun:    curCopy,
		History:       histCopy,
	}
}

func (m *Manager) TriggerNow() (domain.AutomationSnapshot, error) {
	if err := m.startPipeline("manual"); err != nil {
		return m.Snapshot(), err
	}
	return m.Snapshot(), nil
}

func (m *Manager) CancelCurrent() domain.AutomationSnapshot {
	m.mu.Lock()
	cancel := m.cancelRun
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	m.dlMgr.Cancel()
	m.arcMgr.Cancel()
	return m.Snapshot()
}

func (m *Manager) Close() {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.closed = true
	cancel := m.cancelRun
	close(m.stopCh)
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (m *Manager) cronLoop() {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-m.stopCh:
			return
		case now := <-ticker.C:
			localNow := now.In(time.Local)
			minKey := localNow.Format("2006-01-02 15:04")

			schedCfg := m.cfgMgr.GetRawConfig().Schedule
			if !schedCfg.Enabled {
				continue
			}
			effCron, err := BuildEffectiveCron(schedCfg)
			if err != nil {
				continue
			}
			parsed, err := ParseCron(effCron)
			if err != nil || !parsed.Matches(localNow) {
				continue
			}

			m.mu.Lock()
			alreadyFired := m.lastMinuteKey == minKey
			if !alreadyFired {
				m.lastMinuteKey = minKey
			}
			m.mu.Unlock()
			if alreadyFired {
				continue
			}

			slog.Info("scheduled pipeline triggered", "cron", effCron, "at", minKey)
			_ = m.startPipeline("scheduled")
		}
	}
}

func (m *Manager) startPipeline(trigger string) error {
	m.mu.Lock()
	if m.running || m.dlMgr.IsRunning() || m.arcMgr.IsRunning() {
		m.mu.Unlock()
		return errors.New("当前已有下载、归档或流水线任务正在运行")
	}

	stepsCfg := m.cfgMgr.GetRawConfig().Schedule.Steps
	stepDefs := []struct {
		id      string
		enabled bool
	}{
		{"update_ytdlp", stepsCfg.UpdateYtDlp},
		{"download", stepsCfg.Download},
		{"clean_noise", stepsCfg.CleanNoise},
		{"archive_webdav", stepsCfg.ArchiveWebDAV},
		{"git_sync", stepsCfg.GitSync},
	}

	initialSteps := make([]domain.PipelineStepResult, 0, len(stepDefs))
	for _, sd := range stepDefs {
		st := "pending"
		summary := ""
		if !sd.enabled {
			st = "skipped"
			summary = "配置未勾选启用"
		}
		initialSteps = append(initialSteps, domain.PipelineStepResult{
			Step:    sd.id,
			Status:  st,
			Summary: summary,
		})
	}

	ctx, cancel := context.WithCancel(context.Background())
	m.cancelRun = cancel
	m.running = true
	m.currentRun = &domain.PipelineRunRecord{
		ID:        fmt.Sprintf("run-%d", time.Now().UnixMilli()),
		Trigger:   trigger,
		StartedAt: time.Now().Format("2006-01-02 15:04:05"),
		Status:    "running",
		Steps:     initialSteps,
	}
	m.revision++
	runID := m.currentRun.ID
	m.mu.Unlock()
	m.emitLog("info", fmt.Sprintf("开始执行自动化流水线 (%s, %s)", runID, trigger))
	m.notify()

	go m.executePipeline(ctx, runID, trigger, time.Now(), stepsCfg)
	return nil
}

func (m *Manager) executePipeline(ctx context.Context, runID, trigger string, startedAt time.Time, steps config.PipelineStepsConfig) {
	hasError := false
	hasPartial := false
	var dlSummary downloader.BatchSummary
	var hasDownload bool

	runStep := func(idx int, stepID string, enabled bool, fn func() (status string, summary string)) {
		if !enabled {
			return
		}
		if ctx.Err() != nil {
			m.updateStep(idx, "skipped", "流水线已取消", 0)
			return
		}
		m.setStepRunning(idx, stepID)
		t0 := time.Now()
		st, sum := fn()
		dur := time.Since(t0).Milliseconds()
		m.updateStep(idx, st, sum, dur)
		if st == "failed" {
			hasError = true
			m.emitLog("error", fmt.Sprintf("流水线步骤 [%s] 失败：%s", stepID, sum))
		} else if st == "skipped" {
			hasPartial = true
			m.emitLog("warn", fmt.Sprintf("流水线步骤 [%s] 跳过：%s", stepID, sum))
		} else {
			m.emitLog("info", fmt.Sprintf("流水线步骤 [%s] 完成：%s", stepID, sum))
		}
	}

	// Step 0: Optional yt-dlp update
	runStep(0, "update_ytdlp", steps.UpdateYtDlp, func() (string, string) {
		snap, err := m.toolMgr.CheckUpdates(ctx)
		if err != nil {
			return "skipped", fmt.Sprintf("检查更新跳过：%v", err)
		}
		for _, t := range snap.Tools {
			if t.ID == "yt-dlp" && t.UpdateAvailable {
				if _, uErr := m.toolMgr.InstallOrUpdate(ctx, "yt-dlp"); uErr != nil {
					return "failed", fmt.Sprintf("更新 yt-dlp 失败：%v", uErr)
				}
				return "succeeded", fmt.Sprintf("已热更新 yt-dlp 至 %s", t.LatestVersion)
			}
		}
		return "succeeded", "yt-dlp 已是最新版本"
	})

	// Step 1: Batch Download
	runStep(1, "download", steps.Download, func() (string, string) {
		if err := m.dlMgr.Reload(); err != nil {
			return "failed", err.Error()
		}
		done, err := m.dlMgr.StartWithWait(nil, true)
		if err != nil {
			return "failed", err.Error()
		}
		select {
		case <-done:
		case <-ctx.Done():
			m.dlMgr.Cancel()
			<-done
			return "failed", "下载被取消"
		}
		dlSummary = m.dlMgr.LastBatchSummary()
		hasDownload = true
		succ, fail, canc := m.dlMgr.BatchCounts()
		if canc > 0 {
			return "failed", fmt.Sprintf("下载已取消 (成功 %d / 取消 %d)", succ, canc)
		}
		if fail > 0 {
			hasPartial = true
			return "succeeded", fmt.Sprintf("部分来源失败：成功 %d，失败 %d", succ, fail)
		}
		return "succeeded", fmt.Sprintf("全部 %d 个来源下载完成", succ)
	})

	// Step 2: Noise Cleanup + Local index.csv guarantee
	runStep(2, "clean_noise", steps.CleanNoise, func() (string, string) {
		cleanRes, err := archiver.AutoCleanLocalNoise(ctx, m.cfgMgr)
		if err != nil {
			return "failed", err.Error()
		}
		_, _ = workspace.SyncLocalAuthorIndexes(m.cfgMgr.ResolveOutputRoot(), m.cfgMgr.GetRawConfig().Download.ArchiveFilename)
		return "succeeded", fmt.Sprintf("清理 %d 项噪音残留", cleanRes.RemovedCount)
	})

	// Step 3: WebDAV Archive (Gracefully skips if FNOS NAS is powered off!)
	runStep(3, "archive_webdav", steps.ArchiveWebDAV, func() (string, string) {
		wcfg := m.cfgMgr.GetRawConfig().WebDAV
		if !wcfg.Enabled || wcfg.URL == "" {
			return "skipped", "未启用 WebDAV 归档配置"
		}
		probe := webdav.Probe(ctx, wcfg)
		if !probe.Online {
			if probe.Status == "standby" {
				slog.Info("archive skipped: FNOS WebDAV offline standby", "url", wcfg.URL)
				return "skipped", "归档 NAS 当前关机离线，本地视频已安全保留待下次自动补传"
			}
			return "failed", probe.Message
		}

		planDone, err := m.arcMgr.PlanWithWait()
		if err != nil {
			return "failed", err.Error()
		}
		select {
		case <-planDone:
		case <-ctx.Done():
			m.arcMgr.Cancel()
			<-planDone
			return "failed", "归档预检已取消"
		}

		arcSnap := m.arcMgr.Snapshot()
		if !arcSnap.CanStart {
			return "failed", fmt.Sprintf("归档预检阻塞：%s", arcSnap.RecordMessage)
		}

		execDone, err := m.arcMgr.StartWithWait()
		if err != nil {
			return "failed", err.Error()
		}
		select {
		case <-execDone:
		case <-ctx.Done():
			m.arcMgr.Cancel()
			<-execDone
			return "failed", "归档上传已取消"
		}

		finalArc := m.arcMgr.Snapshot()
		if finalArc.Phase != "completed" {
			return "failed", finalArc.RecordMessage
		}
		return "succeeded", finalArc.RecordMessage
	})

	// Step 4: Git Auto Commit & Push (runs even when WebDAV NAS was offline!)
	runStep(4, "git_sync", steps.GitSync, func() (string, string) {
		gcfg := m.cfgMgr.GetRawConfig().Git
		if !gcfg.Enabled {
			return "skipped", "未启用 Git 自动同步"
		}
		res, err := m.gitMgr.Sync(ctx, "")
		if err != nil {
			return "failed", err.Error()
		}
		return "succeeded", res.Summary
	})

	finalStatus := "succeeded"
	if ctx.Err() != nil {
		finalStatus = "cancelled"
	} else if hasError {
		finalStatus = "failed"
	} else if hasPartial {
		finalStatus = "partial"
	}

	finishedAt := time.Now()
	m.mu.Lock()
	var stepsCopy []domain.PipelineStepResult
	if m.currentRun != nil {
		m.currentRun.CurrentStep = ""
		m.currentRun.FinishedAt = finishedAt.Format("2006-01-02 15:04:05")
		m.currentRun.Status = finalStatus
		finishedRecord := *m.currentRun
		finishedRecord.Steps = append([]domain.PipelineStepResult(nil), m.currentRun.Steps...)
		stepsCopy = append([]domain.PipelineStepResult(nil), m.currentRun.Steps...)
		m.history = append([]domain.PipelineRunRecord{finishedRecord}, m.history...)
		if len(m.history) > maxHistoryRuns {
			m.history = m.history[:maxHistoryRuns]
		}
	}
	m.running = false
	m.cancelRun = nil
	m.revision++
	onComplete := m.onPipelineComplete
	m.mu.Unlock()

	m.emitLog("info", fmt.Sprintf("自动化流水线结束 [%s] (%s)", finalStatus, runID))
	m.notify()
	if onComplete != nil {
		onComplete(PipelineCompleteSummary{
			ID:          runID,
			Trigger:     trigger,
			StartedAt:   startedAt,
			FinishedAt:  finishedAt,
			Status:      finalStatus,
			Steps:       stepsCopy,
			Download:    dlSummary,
			HasDownload: hasDownload,
		})
	}
}

func (m *Manager) setStepRunning(idx int, stepID string) {
	m.mu.Lock()
	if m.currentRun != nil && idx < len(m.currentRun.Steps) {
		m.currentRun.CurrentStep = stepID
		m.currentRun.Steps[idx].Status = "running"
		m.currentRun.Steps[idx].Summary = "正在执行…"
	}
	m.revision++
	m.mu.Unlock()
	m.notify()
}

func (m *Manager) updateStep(idx int, status, summary string, durMs int64) {
	m.mu.Lock()
	if m.currentRun != nil && idx < len(m.currentRun.Steps) {
		m.currentRun.Steps[idx].Status = status
		m.currentRun.Steps[idx].Summary = summary
		m.currentRun.Steps[idx].DurationMs = durMs
	}
	m.revision++
	m.mu.Unlock()
	m.notify()
}

func (m *Manager) emitLog(level, msg string) {
	m.mu.RLock()
	sink := m.logSink
	m.mu.RUnlock()
	if sink != nil {
		sink(level, "scheduler", msg)
	}
}

func (m *Manager) notify() {
	if m.onStateChange != nil {
		m.onStateChange()
	}
}
