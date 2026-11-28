package scheduler

import (
	"testing"
	"time"
)

func TestCronParseAndNextRuns(t *testing.T) {
	cs, err := ParseCron("30 3 * * 0,3")
	if err != nil {
		t.Fatalf("ParseCron failed: %v", err)
	}
	base := time.Date(2026, 11, 28, 18, 0, 0, 0, time.Local) // Saturday
	runs := cs.NextRuns(base, 2)
	if len(runs) != 2 {
		t.Fatalf("expected 2 runs, got %d", len(runs))
	}
	// Next Sunday 03:30 -> 2026-11-29 03:30
	if runs[0].Format("2006-01-02 15:04") != "2026-11-29 03:30" {
		t.Fatalf("unexpected first run: %s", runs[0].Format("2006-01-02 15:04"))
	}
	// Next Wednesday 03:30 -> 2026-12-02 03:30
	if runs[1].Format("2006-01-02 15:04") != "2026-12-02 03:30" {
		t.Fatalf("unexpected second run: %s", runs[1].Format("2006-01-02 15:04"))
	}
}
