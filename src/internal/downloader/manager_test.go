package downloader

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"ytb-dl-tool/internal/config"
	"ytb-dl-tool/internal/domain"
	"ytb-dl-tool/internal/workspace"
)

type stubTools struct {
	ytdlp string
}

func (s stubTools) ResolveBinary(id string) (string, string, bool) {
	if id == "yt-dlp" && s.ytdlp != "" {
		return s.ytdlp, "custom", true
	}
	return "", "", false
}

// TestHelperYtDlpProcess acts as a fake yt-dlp subprocess when invoked by runSingleTask tests.
func TestHelperYtDlpProcess(t *testing.T) {
	scenario := os.Getenv("GO_HELPER_SCENARIO")
	if scenario == "" {
		return
	}

	switch scenario {
	case "early_exit_members_only":
		fmt.Fprintln(os.Stdout, "[download] Downloading item 1 of 5")
		fmt.Fprintln(os.Stderr, "ERROR: [youtube] vip12345678: Join this channel to get access to members-only content like this video, and other exclusive perks.")
		fmt.Fprintln(os.Stderr, "ERROR: [youtube:tab] prem9999999: Premieres in 3 hours")
		os.Exit(1)
	case "mixed_skipped_and_real_error":
		fmt.Fprintln(os.Stdout, "[download] Downloading item 1 of 3")
		fmt.Fprintln(os.Stderr, "ERROR: [youtube] priv1111111: Private video. Sign in if you've been granted access to this video")
		fmt.Fprintln(os.Stderr, "ERROR: [youtube] real2222222: HTTP Error 429: Too Many Requests")
		os.Exit(1)
	case "download_progress_and_dedup":
		fmt.Fprintln(os.Stdout, `download:__YTB_DL_TOOL_PROGRESS__{"media_id":"vid001","title":"First Video","filename":"2026/20260101/vid001.f137.mp4","percent":"50.0%","downloaded_bytes":"1.0MiB","total_bytes":"2.0MiB","speed":"1.0MiB/s","eta":"00:01"}`)
		fmt.Fprintln(os.Stdout, `download:__YTB_DL_TOOL_PROGRESS__{"media_id":"vid001","title":"First Video","filename":"2026/20260101/vid001.f137.mp4","percent":"100.0%","downloaded_bytes":"2.0MiB","total_bytes":"2.0MiB","speed":"2.0MiB/s","eta":"00:00"}`)
		fmt.Fprintln(os.Stdout, `[Merger] Merging formats into "2026/20260101/vid001.mkv"`)
		os.Exit(0)
	}
	os.Exit(2)
}

func newTestManager(t *testing.T) (*Manager, string) {
	t.Helper()
	tmpDir := t.TempDir()
	cfgPath := filepath.Join(tmpDir, "data", "configs", "base.toml")
	cfgMgr, err := config.NewManager(cfgPath)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	mgr := NewManager(cfgMgr, stubTools{ytdlp: os.Args[0]}, nil)
	return mgr, tmpDir
}

func TestParseSkippedVideo_InaccessibleVariants(t *testing.T) {
	cases := []struct {
		name      string
		line      string
		wantMatch bool
		wantID    string
	}{
		{
			name:      "members-only standard",
			line:      "ERROR: [youtube] abc123DEF45: Join this channel to get access to members-only content like this video, and other exclusive perks.",
			wantMatch: true,
			wantID:    "abc123DEF45",
		},
		{
			name:      "youtube tab extractor private",
			line:      "ERROR: [youtube:tab] xyz98765432: Private video. Sign in if you've been granted access to this video",
			wantMatch: true,
			wantID:    "xyz98765432",
		},
		{
			name:      "upcoming premiere",
			line:      "ERROR: [youtube] prem1122334: Premieres in 12 hours",
			wantMatch: true,
			wantID:    "prem1122334",
		},
		{
			name:      "live event offline",
			line:      "ERROR: [youtube] live5566778: This live event will begin in 2 days.",
			wantMatch: true,
			wantID:    "live5566778",
		},
		{
			name:      "geo-blocked",
			line:      "ERROR: [youtube] geo11223344: The uploader has not made this video available in your country",
			wantMatch: true,
			wantID:    "geo11223344",
		},
		{
			name:      "age-restricted",
			line:      "ERROR: [youtube] age11223344: Sign in to confirm your age. This video may be inappropriate for some users.",
			wantMatch: true,
			wantID:    "age11223344",
		},
		{
			name:      "youtube premium",
			line:      "ERROR: [youtube] premMusic12: This video is only available to Music Premium members",
			wantMatch: true,
			wantID:    "premMusic12",
		},
		{
			name:      "requires payment",
			line:      "ERROR: [youtube] pay12345678: This video requires payment to watch.",
			wantMatch: true,
			wantID:    "pay12345678",
		},
		{
			name:      "generic ERROR line with inaccessible marker",
			line:      "ERROR: Video unavailable. This video has been removed by the uploader",
			wantMatch: true,
			wantID:    "",
		},
		{
			name:      "real HTTP 429 error must NOT match",
			line:      "ERROR: [youtube] net12345678: HTTP Error 429: Too Many Requests",
			wantMatch: false,
		},
		{
			name:      "real cookie/auth failure must NOT match",
			line:      "ERROR: [youtube] auth1234567: Sign in to confirm you’re not a bot",
			wantMatch: false,
		},
	}

	idx, tot := 1, 10
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := parseSkippedVideo(tc.line, &idx, &tot)
			if tc.wantMatch && got == nil {
				t.Fatalf("expected skipped video match for %q, got nil", tc.line)
			}
			if !tc.wantMatch && got != nil {
				t.Fatalf("expected nil for real error %q, got %+v", tc.line, got)
			}
			if tc.wantMatch && got.MediaID != tc.wantID {
				t.Fatalf("MediaID = %q, want %q", got.MediaID, tc.wantID)
			}
		})
	}
}

func TestRunSingleTask_EarlyExitInaccessibleMarkedSucceeded(t *testing.T) {
	mgr, tmpDir := newTestManager(t)

	var logMu sync.Mutex
	var warnLogs []string
	mgr.SetLogSink(func(level, source, message string) {
		if level == "warn" {
			logMu.Lock()
			warnLogs = append(warnLogs, message)
			logMu.Unlock()
		}
	})

	task := PlannedTask{
		ID:          "source-001",
		Index:       1,
		Name:        "VIP Channel",
		URL:         "https://www.youtube.com/@vip",
		ArchivePath: filepath.Join(tmpDir, "out", "archive.txt"),
		WorkingDir:  tmpDir,
	}
	mgr.mu.Lock()
	mgr.tasks = []PlannedTask{task}
	mgr.taskStates[task.ID] = "pending"
	mgr.mu.Unlock()

	t.Setenv("GO_HELPER_SCENARIO", "early_exit_members_only")
	argv := []string{os.Args[0], "-test.run=^TestHelperYtDlpProcess$"}
	mgr.runSingleTask(context.Background(), task, argv)

	snap := mgr.Snapshot()
	if len(snap.Tasks) != 1 {
		t.Fatalf("expected 1 task, got %d", len(snap.Tasks))
	}
	tv := snap.Tasks[0]
	if tv.Status != "succeeded" {
		t.Fatalf("expected task status 'succeeded' when only inaccessible videos skipped (even without playlist finished line), got %q (err=%v)", tv.Status, tv.FailureReason)
	}
	if len(tv.SkippedVideos) != 2 {
		t.Fatalf("expected 2 skipped videos, got %d", len(tv.SkippedVideos))
	}

	logMu.Lock()
	warnCount := len(warnLogs)
	logMu.Unlock()
	if warnCount == 0 {
		t.Fatalf("expected at least 1 warn log emitted via logSink")
	}
}

func TestRunSingleTask_MixedSkippedAndRealErrorFails(t *testing.T) {
	mgr, tmpDir := newTestManager(t)
	task := PlannedTask{
		ID:          "source-002",
		Index:       1,
		Name:        "Mixed Channel",
		URL:         "https://www.youtube.com/@mixed",
		ArchivePath: filepath.Join(tmpDir, "out", "archive.txt"),
		WorkingDir:  tmpDir,
	}
	mgr.mu.Lock()
	mgr.tasks = []PlannedTask{task}
	mgr.taskStates[task.ID] = "pending"
	mgr.mu.Unlock()

	t.Setenv("GO_HELPER_SCENARIO", "mixed_skipped_and_real_error")
	argv := []string{os.Args[0], "-test.run=^TestHelperYtDlpProcess$"}
	mgr.runSingleTask(context.Background(), task, argv)

	snap := mgr.Snapshot()
	tv := snap.Tasks[0]
	if tv.Status != "failed" {
		t.Fatalf("expected task status 'failed' when real error is present, got %q", tv.Status)
	}
	if len(tv.SkippedVideos) != 1 {
		t.Fatalf("expected 1 skipped video recorded alongside failure, got %d", len(tv.SkippedVideos))
	}
}

func TestRunSingleTask_TracksDownloadedVideosDeduplicated(t *testing.T) {
	mgr, tmpDir := newTestManager(t)
	task := PlannedTask{
		ID:          "source-003",
		Index:       1,
		Name:        "Normal Channel",
		URL:         "https://www.youtube.com/@normal",
		ArchivePath: filepath.Join(tmpDir, "out", "archive.txt"),
		WorkingDir:  tmpDir,
	}
	mgr.mu.Lock()
	mgr.tasks = []PlannedTask{task}
	mgr.taskStates[task.ID] = "pending"
	mgr.mu.Unlock()

	t.Setenv("GO_HELPER_SCENARIO", "download_progress_and_dedup")
	argv := []string{os.Args[0], "-test.run=^TestHelperYtDlpProcess$"}
	mgr.runSingleTask(context.Background(), task, argv)

	snap := mgr.Snapshot()
	tv := snap.Tasks[0]
	if tv.Status != "succeeded" {
		t.Fatalf("expected succeeded, got %q", tv.Status)
	}
	if tv.DownloadedCount != 1 || len(tv.DownloadedVideos) != 1 {
		t.Fatalf("expected 1 deduplicated downloaded video, got count=%d len=%d", tv.DownloadedCount, len(tv.DownloadedVideos))
	}
	if tv.DownloadedVideos[0].MediaID != "vid001" || tv.DownloadedVideos[0].Filename != "2026/20260101/vid001.mkv" {
		t.Fatalf("unexpected downloaded video: %+v", tv.DownloadedVideos[0])
	}
}

func TestBuildCustomTask(t *testing.T) {
	tmpDir := t.TempDir()
	opts := PlanOptions{
		ConfigsDir:      filepath.Join(tmpDir, "configs"),
		WorkDir:         tmpDir,
		OutputRoot:      filepath.Join(tmpDir, "video"),
		YtDlpExecutable: "yt-dlp",
		Behavior: config.DownloadBehaviorConfig{
			OutputDir:       "video",
			ArchiveFilename: "archive.txt",
			OutputTemplate:  "%(id)s.%(ext)s",
		},
		ResolvedPolicies: map[string]workspace.ResolvedPolicy{
			"clean": {DownloadConditions: "!is_live"},
		},
	}

	task, err := BuildCustomTask(opts, domain.CustomDownloadRequest{
		URL:             "https://www.youtube.com/watch?v=dQw4w9WgXcQ",
		OutputDirectory: "adhoc/demo",
		Profile:         "clean",
		Incremental:     true,
		Name:            "Demo Video",
	})
	if err != nil {
		t.Fatalf("BuildCustomTask: %v", err)
	}
	if task.Name != "Demo Video" || task.OutputDirectory != "adhoc/demo" || !task.Incremental {
		t.Fatalf("unexpected planned custom task: %+v", task)
	}
	if task.MatchFilter == "" {
		t.Fatalf("expected non-empty matchFilter for profile 'clean'")
	}

	if _, err := BuildCustomTask(opts, domain.CustomDownloadRequest{URL: ""}); err == nil {
		t.Fatalf("expected error for empty URL")
	}
	if _, err := BuildCustomTask(opts, domain.CustomDownloadRequest{URL: "https://youtu.be/abc", OutputDirectory: "../../escape"}); err == nil {
		t.Fatalf("expected error for path traversal outputDirectory")
	}
}
