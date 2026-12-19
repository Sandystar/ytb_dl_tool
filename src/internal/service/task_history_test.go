package service

import (
	"fmt"
	"path/filepath"
	"sync"
	"testing"

	"ytb-dl-tool/internal/domain"
)

func TestTaskHistoryStore_CRUDAndPersistence(t *testing.T) {
	tmpDir := t.TempDir()
	filePath := filepath.Join(tmpDir, "task_history.json")

	store := NewTaskHistoryStore(filePath, 200)
	resp := store.GetResponse()
	if resp.Summary.TotalRuns != 0 || len(resp.Records) != 0 {
		t.Fatalf("expected empty store, got %+v", resp)
	}

	err := store.Append(domain.TaskHistoryItem{
		ID:           "run-1",
		Kind:         "download",
		Trigger:      "manual",
		StartedAt:    "2026-01-01 10:00:00",
		FinishedAt:   "2026-01-01 10:01:00",
		DurationMs:   60000,
		Status:       "succeeded",
		Targets:      []string{"Channel A"},
		NewCount:     3,
		SkippedCount: 1,
		Summary:      "ok",
	})
	if err != nil {
		t.Fatalf("Append 1: %v", err)
	}

	err = store.Append(domain.TaskHistoryItem{
		ID:          "run-2",
		Kind:        "archive",
		Trigger:     "manual",
		StartedAt:   "2026-01-01 11:00:00",
		FinishedAt:  "2026-01-01 11:02:00",
		DurationMs:  120000,
		Status:      "failed",
		FailedCount: 1,
		Summary:     "webdav failed",
		Error:       "connection refused",
	})
	if err != nil {
		t.Fatalf("Append 2: %v", err)
	}

	// Reload from disk into a fresh store instance
	reloaded := NewTaskHistoryStore(filePath, 200)
	resp = reloaded.GetResponse()
	if resp.Summary.TotalRuns != 2 || resp.Summary.SuccessRuns != 1 || resp.Summary.FailedRuns != 1 {
		t.Fatalf("unexpected summary after reload: %+v", resp.Summary)
	}
	if resp.Summary.TotalDownloaded != 3 || resp.Summary.TotalSkipped != 1 || resp.Summary.TotalFailed != 1 {
		t.Fatalf("unexpected aggregate counts: %+v", resp.Summary)
	}
	if resp.Records[0].ID != "run-2" || resp.Summary.LastStatus != "failed" {
		t.Fatalf("expected newest-first order, got %+v", resp.Records)
	}
	if resp.Records[1].DownloadedVideos == nil || resp.Records[1].SkippedVideos == nil {
		t.Fatalf("expected non-nil slices on normalized record")
	}

	if err := reloaded.Delete("run-2"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	resp = reloaded.GetResponse()
	if resp.Summary.TotalRuns != 1 || resp.Records[0].ID != "run-1" {
		t.Fatalf("unexpected records after delete: %+v", resp.Records)
	}

	if err := reloaded.Clear(); err != nil {
		t.Fatalf("Clear: %v", err)
	}
	resp = reloaded.GetResponse()
	if resp.Summary.TotalRuns != 0 || len(resp.Records) != 0 {
		t.Fatalf("expected empty store after clear, got %+v", resp)
	}
}

func TestTaskHistoryStore_CapAndUpdateLimit(t *testing.T) {
	tmpDir := t.TempDir()
	filePath := filepath.Join(tmpDir, "task_history.json")
	store := NewTaskHistoryStore(filePath, 10)

	for i := 1; i <= 15; i++ {
		if err := store.Append(domain.TaskHistoryItem{
			ID:     fmt.Sprintf("id-%02d", i),
			Kind:   "download",
			Status: "succeeded",
		}); err != nil {
			t.Fatalf("Append %d: %v", i, err)
		}
	}

	resp := store.GetResponse()
	if len(resp.Records) != 10 {
		t.Fatalf("expected capped at 10, got %d", len(resp.Records))
	}
	if resp.Records[0].ID != "id-15" || resp.Records[9].ID != "id-06" {
		t.Fatalf("unexpected cap order: first=%s last=%s", resp.Records[0].ID, resp.Records[9].ID)
	}

	// UpdateLimit clamps below min (10) to 10, and trims if larger
	store2 := NewTaskHistoryStore(filepath.Join(tmpDir, "h2.json"), 20)
	for i := 1; i <= 15; i++ {
		_ = store2.Append(domain.TaskHistoryItem{ID: fmt.Sprintf("x-%d", i), Status: "succeeded"})
	}
	if err := store2.UpdateLimit(10); err != nil {
		t.Fatalf("UpdateLimit: %v", err)
	}
	if got := len(store2.GetResponse().Records); got != 10 {
		t.Fatalf("expected 10 after UpdateLimit(10), got %d", got)
	}
}

func TestTaskHistoryStore_ConcurrentAccess(t *testing.T) {
	tmpDir := t.TempDir()
	store := NewTaskHistoryStore(filepath.Join(tmpDir, "concurrent.json"), 50)

	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_ = store.Append(domain.TaskHistoryItem{
				ID:     fmt.Sprintf("c-%d", idx),
				Kind:   "custom",
				Status: "succeeded",
			})
			_ = store.GetResponse()
		}(i)
	}
	wg.Wait()

	if got := len(store.GetResponse().Records); got != 20 {
		t.Fatalf("expected 20 records, got %d", got)
	}
}
