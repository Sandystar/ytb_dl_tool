package logger

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"ytb-dl-tool/internal/domain"
)

const maxRingEntries = 1000

// Manager owns daily-rotating log files under ./data/logs/app-YYYY-MM-DD.log
// and periodically purges expired historical logs according to retentionDays.
type Manager struct {
	mu            sync.Mutex
	logsDir       string
	currentDate   string
	currentFile   *os.File
	levelVar      *slog.LevelVar
	retentionDays atomic.Int32
	stopCh        chan struct{}
	closed        bool
	slogger       *slog.Logger

	ringMu  sync.RWMutex
	entries []domain.AppLogEntry
	nextSeq int64
	onEntry func(domain.AppLogEntry)
}

func NewManager(logsDir string, level string, retentionDays int) (*Manager, error) {
	if err := os.MkdirAll(logsDir, 0o755); err != nil {
		return nil, err
	}
	lvl := &slog.LevelVar{}
	lvl.Set(parseLevel(level))

	m := &Manager{
		logsDir:  logsDir,
		levelVar: lvl,
		stopCh:   make(chan struct{}),
		nextSeq:  1,
	}
	if retentionDays <= 0 {
		retentionDays = 7
	}
	m.retentionDays.Store(int32(retentionDays))

	if err := m.rotateIfNeededLocked(time.Now()); err != nil {
		return nil, err
	}

	multiWriter := io.MultiWriter(os.Stdout, m)
	handler := slog.NewTextHandler(multiWriter, &slog.HandlerOptions{Level: lvl})
	m.slogger = slog.New(handler)
	slog.SetDefault(m.slogger)

	// Run initial cleanup at startup, then every 24 hours in background.
	_ = m.CleanupExpiredLogs()
	go m.cleanupLoop()

	return m, nil
}

func (m *Manager) Logger() *slog.Logger {
	return m.slogger
}

// SetOnEntry registers a callback invoked whenever a new AppLogEntry is appended.
func (m *Manager) SetOnEntry(fn func(domain.AppLogEntry)) {
	m.ringMu.Lock()
	m.onEntry = fn
	m.ringMu.Unlock()
}

// Append records a structured log entry in the UI ring buffer and writes it to slogger.
func (m *Manager) Append(level, source, message string) {
	lvl := normalizeAppLogLevel(level)
	if strings.TrimSpace(source) == "" {
		source = "system"
	}

	m.ringMu.Lock()
	entry := domain.AppLogEntry{
		Sequence: m.nextSeq,
		Time:     time.Now().Format("2006-01-02 15:04:05"),
		Level:    lvl,
		Source:   source,
		Message:  message,
	}
	m.nextSeq++
	m.entries = append(m.entries, entry)
	if len(m.entries) > maxRingEntries {
		m.entries = append([]domain.AppLogEntry(nil), m.entries[len(m.entries)-maxRingEntries:]...)
	}
	cb := m.onEntry
	m.ringMu.Unlock()

	if m.slogger != nil {
		switch lvl {
		case "debug":
			m.slogger.Debug(message, "source", source)
		case "warn":
			m.slogger.Warn(message, "source", source)
		case "error":
			m.slogger.Error(message, "source", source)
		default:
			m.slogger.Info(message, "source", source)
		}
	}

	if cb != nil {
		cb(entry)
	}
}

// GetEntries returns a copy of all buffered UI log entries.
func (m *Manager) GetEntries() []domain.AppLogEntry {
	m.ringMu.RLock()
	defer m.ringMu.RUnlock()
	if len(m.entries) == 0 {
		return []domain.AppLogEntry{}
	}
	cp := make([]domain.AppLogEntry, len(m.entries))
	copy(cp, m.entries)
	return cp
}

// ClearEntries clears the in-memory UI log ring buffer.
func (m *Manager) ClearEntries() {
	m.ringMu.Lock()
	m.entries = nil
	m.ringMu.Unlock()
}

func (m *Manager) UpdatePolicy(level string, retentionDays int) {
	m.levelVar.Set(parseLevel(level))
	if retentionDays <= 0 {
		retentionDays = 7
	}
	m.retentionDays.Store(int32(retentionDays))
	_ = m.CleanupExpiredLogs()
}

func (m *Manager) Write(p []byte) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return len(p), nil
	}
	if err := m.rotateIfNeededLocked(time.Now()); err != nil {
		return 0, err
	}
	if m.currentFile == nil {
		return len(p), nil
	}
	return m.currentFile.Write(p)
}

func (m *Manager) rotateIfNeededLocked(now time.Time) error {
	dateKey := now.Format("2006-01-02")
	if m.currentFile != nil && m.currentDate == dateKey {
		return nil
	}
	if m.currentFile != nil {
		_ = m.currentFile.Close()
		m.currentFile = nil
	}
	logPath := filepath.Join(m.logsDir, fmt.Sprintf("app-%s.log", dateKey))
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	m.currentDate = dateKey
	m.currentFile = f
	return nil
}

func (m *Manager) CleanupExpiredLogs() error {
	days := int(m.retentionDays.Load())
	if days <= 0 {
		days = 7
	}
	cutoffDate := time.Now().In(time.Local).AddDate(0, 0, -(days - 1))
	cutoffDay := time.Date(cutoffDate.Year(), cutoffDate.Month(), cutoffDate.Day(), 0, 0, 0, 0, time.Local)

	entries, err := os.ReadDir(m.logsDir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasPrefix(name, "app-") || !strings.HasSuffix(name, ".log") {
			continue
		}
		dateStr := strings.TrimSuffix(strings.TrimPrefix(name, "app-"), ".log")
		fileDay, parseErr := time.ParseInLocation("2006-01-02", dateStr, time.Local)
		if parseErr != nil {
			continue
		}
		if fileDay.Before(cutoffDay) {
			_ = os.Remove(filepath.Join(m.logsDir, name))
		}
	}
	return nil
}

func (m *Manager) cleanupLoop() {
	ticker := time.NewTicker(24 * time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-m.stopCh:
			return
		case <-ticker.C:
			_ = m.CleanupExpiredLogs()
		}
	}
}

func (m *Manager) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil
	}
	m.closed = true
	close(m.stopCh)
	if m.currentFile != nil {
		err := m.currentFile.Close()
		m.currentFile = nil
		return err
	}
	return nil
}

func normalizeAppLogLevel(level string) string {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "debug":
		return "debug"
	case "warn", "warning":
		return "warn"
	case "error", "stderr":
		return "error"
	default:
		return "info"
	}
}

func parseLevel(level string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
