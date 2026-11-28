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
)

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
