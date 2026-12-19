package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"ytb-dl-tool/internal/domain"
)

const (
	defaultTaskHistoryLimit = 200
	minTaskHistoryLimit     = 10
	maxTaskHistoryLimit     = 2000
)

// TaskHistoryStore manages persistent task execution records in <dataDir>/task_history.json.
type TaskHistoryStore struct {
	mu       sync.Mutex
	filePath string
	limit    int
	records  []domain.TaskHistoryItem
}

// NewTaskHistoryStore initializes a TaskHistoryStore and loads existing records if present.
func NewTaskHistoryStore(filePath string, limit int) *TaskHistoryStore {
	s := &TaskHistoryStore{
		filePath: filePath,
		limit:    normalizeHistoryLimit(limit),
		records:  []domain.TaskHistoryItem{},
	}
	s.load()
	return s
}

func normalizeHistoryLimit(limit int) int {
	if limit <= 0 {
		return defaultTaskHistoryLimit
	}
	if limit < minTaskHistoryLimit {
		return minTaskHistoryLimit
	}
	if limit > maxTaskHistoryLimit {
		return maxTaskHistoryLimit
	}
	return limit
}

func (s *TaskHistoryStore) load() {
	if s.filePath == "" {
		return
	}
	data, err := os.ReadFile(s.filePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return
		}
		return
	}
	var loaded []domain.TaskHistoryItem
	if err := json.Unmarshal(data, &loaded); err != nil {
		return
	}
	if len(loaded) > s.limit {
		loaded = loaded[:s.limit]
	}
	for i := range loaded {
		normalizeTaskHistoryItem(&loaded[i])
	}
	s.records = loaded
}

// UpdateLimit updates the max record cap, trims older records if needed, and persists.
func (s *TaskHistoryStore) UpdateLimit(limit int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.limit = normalizeHistoryLimit(limit)
	if len(s.records) > s.limit {
		s.records = append([]domain.TaskHistoryItem(nil), s.records[:s.limit]...)
		if err := s.saveLocked(s.records); err != nil {
			return err
		}
	}
	return nil
}

// Append prepends a new history item (newest first), enforces the limit cap, and atomically persists.
func (s *TaskHistoryStore) Append(item domain.TaskHistoryItem) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	cp := cloneTaskHistoryItem(item)
	if cp.ID == "" {
		cp.ID = fmt.Sprintf("hist-%d", time.Now().UnixNano())
	}

	next := make([]domain.TaskHistoryItem, 0, min(len(s.records)+1, s.limit))
	next = append(next, cp)
	next = append(next, s.records...)
	if len(next) > s.limit {
		next = next[:s.limit]
	}
	if err := s.saveLocked(next); err != nil {
		return err
	}
	s.records = next
	return nil
}

// GetResponse returns a deep copy of all stored records alongside aggregated summary stats.
func (s *TaskHistoryStore) GetResponse() domain.TaskHistoryResponse {
	s.mu.Lock()
	defer s.mu.Unlock()

	recordsCopy := make([]domain.TaskHistoryItem, len(s.records))
	summary := domain.TaskHistorySummary{
		TotalRuns: len(s.records),
	}
	for i, r := range s.records {
		recordsCopy[i] = cloneTaskHistoryItem(r)
		switch r.Status {
		case "succeeded":
			summary.SuccessRuns++
		case "partial":
			summary.PartialRuns++
		case "failed":
			summary.FailedRuns++
		case "cancelled":
			summary.CancelledRuns++
		}
		summary.TotalDownloaded += r.NewCount
		summary.TotalSkipped += r.SkippedCount
		summary.TotalFailed += r.FailedCount
	}
	if len(recordsCopy) > 0 {
		if recordsCopy[0].FinishedAt != "" {
			summary.LastRunAt = recordsCopy[0].FinishedAt
		} else {
			summary.LastRunAt = recordsCopy[0].StartedAt
		}
		summary.LastStatus = recordsCopy[0].Status
	}

	return domain.TaskHistoryResponse{
		Records: recordsCopy,
		Summary: summary,
	}
}

// Delete removes the record with the given ID and persists the updated list.
func (s *TaskHistoryStore) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	idx := -1
	for i, r := range s.records {
		if r.ID == id {
			idx = i
			break
		}
	}
	if idx == -1 {
		return nil
	}

	next := make([]domain.TaskHistoryItem, 0, len(s.records)-1)
	next = append(next, s.records[:idx]...)
	next = append(next, s.records[idx+1:]...)
	if err := s.saveLocked(next); err != nil {
		return err
	}
	s.records = next
	return nil
}

// Clear removes all task history records and persists the empty list.
func (s *TaskHistoryStore) Clear() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	empty := []domain.TaskHistoryItem{}
	if err := s.saveLocked(empty); err != nil {
		return err
	}
	s.records = empty
	return nil
}

func (s *TaskHistoryStore) saveLocked(records []domain.TaskHistoryItem) error {
	if s.filePath == "" {
		return nil
	}
	if records == nil {
		records = []domain.TaskHistoryItem{}
	}
	dir := filepath.Dir(s.filePath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(records, "", "  ")
	if err != nil {
		return err
	}
	tmpFile, err := os.CreateTemp(dir, ".task_history-*.json.tmp")
	if err != nil {
		return err
	}
	tmpName := tmpFile.Name()
	defer func() { _ = os.Remove(tmpName) }()

	if _, err := tmpFile.Write(data); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, s.filePath)
}

func normalizeTaskHistoryItem(r *domain.TaskHistoryItem) {
	if r.Targets == nil {
		r.Targets = []string{}
	}
	if r.DownloadedVideos == nil {
		r.DownloadedVideos = []domain.DownloadedVideo{}
	}
	if r.SkippedVideos == nil {
		r.SkippedVideos = []domain.SkippedVideo{}
	}
	if r.FailedDetails == nil {
		r.FailedDetails = []string{}
	}
}

func cloneTaskHistoryItem(r domain.TaskHistoryItem) domain.TaskHistoryItem {
	cp := r
	cp.Targets = append([]string{}, r.Targets...)
	cp.DownloadedVideos = append([]domain.DownloadedVideo{}, r.DownloadedVideos...)
	cp.SkippedVideos = append([]domain.SkippedVideo{}, r.SkippedVideos...)
	cp.FailedDetails = append([]string{}, r.FailedDetails...)
	if r.Steps != nil {
		cp.Steps = append([]domain.PipelineStepResult{}, r.Steps...)
	}
	normalizeTaskHistoryItem(&cp)
	return cp
}
