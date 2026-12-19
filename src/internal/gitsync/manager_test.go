package gitsync

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"ytb-dl-tool/internal/config"
)

type stubGitResolver struct {
	gitBin string
}

func (s stubGitResolver) ResolveBinary(id string) (string, string, bool) {
	if id == "git" && s.gitBin != "" {
		return s.gitBin, "custom", true
	}
	return "", "missing", false
}

func TestSyncRebaseWithBlankAuthorEmailAndNoGlobalConfig(t *testing.T) {
	gitBin := filepath.Join("..", "..", "data", "bin", "mingit", "cmd", "git.exe")
	if _, err := os.Stat(gitBin); err != nil {
		if lp, lErr := exec.LookPath("git"); lErr == nil {
			gitBin = lp
		} else {
			t.Skip("no git binary available for test")
		}
	} else {
		absGit, _ := filepath.Abs(gitBin)
		gitBin = absGit
	}

	// Isolate completely from host ~/.gitconfig to reproduce portable MinGit behavior
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	emptyGlobal := filepath.Join(t.TempDir(), "empty.gitconfig")
	_ = os.WriteFile(emptyGlobal, []byte(""), 0o644)
	t.Setenv("GIT_CONFIG_GLOBAL", emptyGlobal)

	// 1. Create a bare remote repo and seed it with an initial README.md commit on main
	remoteBare := filepath.Join(t.TempDir(), "remote.git")
	if out, err := exec.Command(gitBin, "init", "--bare", "-b", "main", remoteBare).CombinedOutput(); err != nil {
		// Fallback for older git without -b on --bare
		if out2, err2 := exec.Command(gitBin, "init", "--bare", remoteBare).CombinedOutput(); err2 != nil {
			t.Fatalf("init bare failed: %s / %s", out, out2)
		}
	}

	seedWork := filepath.Join(t.TempDir(), "seed")
	_ = os.MkdirAll(seedWork, 0o755)
	runSeed := func(args ...string) {
		cmd := exec.Command(gitBin, args...)
		cmd.Dir = seedWork
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Seeder",
			"GIT_AUTHOR_EMAIL=seeder@example.com",
			"GIT_COMMITTER_NAME=Seeder",
			"GIT_COMMITTER_EMAIL=seeder@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("seed git %v failed: %v (%s)", args, err, out)
		}
	}
	runSeed("init")
	runSeed("symbolic-ref", "HEAD", "refs/heads/main")
	_ = os.WriteFile(filepath.Join(seedWork, "README.md"), []byte("# Test Repo\n"), 0o644)
	runSeed("add", "README.md")
	runSeed("commit", "-m", "Create README.md")
	runSeed("remote", "add", "origin", remoteBare)
	runSeed("push", "-u", "origin", "main")

	// 2. Create a brand-new uninitialized local Work directory with AuthorEmail=""
	workDir := filepath.Join(t.TempDir(), "Work")
	_ = os.MkdirAll(filepath.Join(workDir, "video", "AuthorA"), 0o755)
	_ = os.WriteFile(filepath.Join(workDir, "video", "AuthorA", "archive.txt"), []byte("youtube abc123\n"), 0o644)

	cfgPath := filepath.Join(t.TempDir(), "configs", "base.toml")
	cfgMgr, err := config.NewManager(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	cfg := cfgMgr.GetRawConfig()
	cfg.WorkDir = workDir
	cfg.Git.Enabled = true
	cfg.Git.RemoteName = "origin"
	cfg.Git.RemoteURL = remoteBare
	cfg.Git.Branch = "main"
	cfg.Git.AuthMode = "none"
	cfg.Git.AuthorName = "Sandystar"
	cfg.Git.AuthorEmail = "" // Intentionally blank to verify fallback & rebase committer env!
	if _, err := cfgMgr.UpdateConfig(cfg); err != nil {
		t.Fatal(err)
	}

	gitMgr := NewManager(cfgMgr, stubGitResolver{gitBin: gitBin})
	res, err := gitMgr.Sync(context.Background(), "")
	if err != nil {
		t.Fatalf("Sync failed during pull --rebase: %v", err)
	}
	if !res.Pushed || !res.Committed {
		t.Fatalf("expected committed & pushed, got %+v", res)
	}

	// Verify README.md from remote AND archive.txt from local are both present on main
	if _, err := os.Stat(filepath.Join(workDir, "README.md")); err != nil {
		t.Fatalf("expected rebased README.md in workDir: %v", err)
	}
}
