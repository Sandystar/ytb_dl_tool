package gitsync

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"ytb-dl-tool/internal/archiver"
	"ytb-dl-tool/internal/config"
	"ytb-dl-tool/internal/domain"
	"ytb-dl-tool/internal/procutil"
)

var forbiddenGitMediaExts = map[string]bool{
	".mkv":  true,
	".mp4":  true,
	".webm": true,
	".flv":  true,
	".avi":  true,
	".mov":  true,
	".part": true,
	".ytdl": true,
}

type ToolResolver interface {
	ResolveBinary(id string) (resolvedPath string, source string, installed bool)
}

type Manager struct {
	mu     sync.Mutex
	cfgMgr *config.Manager
	tools  ToolResolver
}

func NewManager(cfgMgr *config.Manager, tools ToolResolver) *Manager {
	return &Manager{
		cfgMgr: cfgMgr,
		tools:  tools,
	}
}

func (m *Manager) resolveGitBinary() (string, error) {
	if m.tools != nil {
		if p, _, ok := m.tools.ResolveBinary("git"); ok && p != "" {
			return p, nil
		}
	}
	return "", errors.New("未配置 Git 工具：请在「工具链托管」页面指定本地 git 可执行文件或一键下载便携版 Git")
}

func RenderCommitMessage(tmpl string, now time.Time, changedCount int) string {
	if strings.TrimSpace(tmpl) == "" {
		tmpl = "更新 {{date}}"
	}
	dateDot := now.Format("2006.01.02")
	dateDash := now.Format("2006-01-02")
	r := strings.NewReplacer(
		"{{date}}", dateDot,
		"{{YYYY.MM.DD}}", dateDot,
		"{{YYYY-MM-DD}}", dateDash,
		"{{count}}", strconv.Itoa(changedCount),
	)
	return strings.TrimSpace(r.Replace(tmpl))
}

func (m *Manager) Status(ctx context.Context) domain.GitStatusSnapshot {
	workDir := m.cfgMgr.ResolveWorkDir()
	rawCfg := m.cfgMgr.GetRawConfig().Git

	gitBin, err := m.resolveGitBinary()
	if err != nil {
		return domain.GitStatusSnapshot{
			Available:      false,
			WorkDir:        workDir,
			RemoteName:     rawCfg.RemoteName,
			RemoteURL:      rawCfg.RemoteURL,
			Branch:         rawCfg.Branch,
			ChangedFiles:   []domain.GitChangedFile{},
			RecentCommits:  []domain.GitCommitSummary{},
			OversizedFiles: []domain.GitChangedFile{},
			PreviewMessage: RenderCommitMessage(rawCfg.CommitTemplate, time.Now(), 0),
			Error:          err.Error(),
		}
	}
	if workDir == "" {
		return domain.GitStatusSnapshot{
			Available:      true,
			WorkDir:        "",
			ChangedFiles:   []domain.GitChangedFile{},
			RecentCommits:  []domain.GitCommitSummary{},
			OversizedFiles: []domain.GitChangedFile{},
			Error:          "尚未配置工作目录 (work_dir)",
		}
	}
	if st, sErr := os.Stat(filepath.Join(workDir, ".git")); sErr != nil || !st.IsDir() {
		return domain.GitStatusSnapshot{
			Available:      true,
			IsRepo:         false,
			WorkDir:        workDir,
			ChangedFiles:   []domain.GitChangedFile{},
			RecentCommits:  []domain.GitCommitSummary{},
			OversizedFiles: []domain.GitChangedFile{},
			Error:          "工作目录尚未初始化为 Git 仓库",
		}
	}

	branchOut, _ := runGitSimple(ctx, gitBin, workDir, "rev-parse", "--abbrev-ref", "HEAD")
	branch := strings.TrimSpace(branchOut)
	if branch == "" {
		branch = rawCfg.Branch
	}

	remoteName := strings.TrimSpace(rawCfg.RemoteName)
	if remoteName == "" {
		remoteName = "origin"
	}
	remoteURLOut, _ := runGitSimple(ctx, gitBin, workDir, "remote", "get-url", remoteName)
	remoteURL := strings.TrimSpace(remoteURLOut)
	if strings.TrimSpace(rawCfg.RemoteURL) != "" {
		remoteURL = strings.TrimSpace(rawCfg.RemoteURL)
	}

	var ahead, behind int
	if abOut, abErr := runGitSimple(ctx, gitBin, workDir, "rev-list", "--left-right", "--count", fmt.Sprintf("HEAD...%s/%s", remoteName, branch)); abErr == nil {
		fields := strings.Fields(abOut)
		if len(fields) == 2 {
			ahead, _ = strconv.Atoi(fields[0])
			behind, _ = strconv.Atoi(fields[1])
		}
	} else if cntOut, cErr := runGitSimple(ctx, gitBin, workDir, "rev-list", "--count", "HEAD"); cErr == nil {
		// Remote tracking ref not fetched yet, count local unpushed commits
		ahead, _ = strconv.Atoi(strings.TrimSpace(cntOut))
	}

	porcelainOut, pErr := runGitRaw(ctx, gitBin, workDir, nil, nil, "-c", "core.quotePath=false", "status", "--porcelain", "-uall")
	var changed []domain.GitChangedFile
	var oversized []domain.GitChangedFile
	maxBytes := int64(rawCfg.MaxFileSizeMB) * 1024 * 1024
	if maxBytes <= 0 {
		maxBytes = 50 * 1024 * 1024
	}

	var statusErr string
	if pErr != nil {
		statusErr = pErr.Error()
	} else {
		for _, rawLine := range strings.Split(strings.TrimRight(string(porcelainOut), "\r\n"), "\n") {
			if len(rawLine) < 4 {
				continue
			}
			code := strings.TrimSpace(rawLine[:2])
			relPath := strings.TrimSpace(rawLine[3:])
			if idx := strings.Index(relPath, " -> "); idx >= 0 {
				relPath = strings.TrimSpace(relPath[idx+4:])
			}
			relPath = strings.Trim(relPath, `"`)
			fullPath := filepath.Join(workDir, filepath.FromSlash(relPath))
			var sz int64
			if st, err := os.Stat(fullPath); err == nil && !st.IsDir() {
				sz = st.Size()
			}
			item := domain.GitChangedFile{
				Status: code,
				Path:   relPath,
				Size:   sz,
			}
			changed = append(changed, item)
			if !strings.Contains(code, "D") && sz > 0 {
				ext := strings.ToLower(filepath.Ext(relPath))
				if sz > maxBytes || forbiddenGitMediaExts[ext] {
					oversized = append(oversized, item)
				}
			}
		}
	}
	if changed == nil {
		changed = []domain.GitChangedFile{}
	}
	if oversized == nil {
		oversized = []domain.GitChangedFile{}
	}

	var commits []domain.GitCommitSummary
	if logOut, lErr := runGitSimple(ctx, gitBin, workDir, "log", "-n", "6", "--date=format:%Y-%m-%d %H:%M", "--pretty=format:%h|%ad|%s"); lErr == nil {
		for _, line := range strings.Split(strings.TrimSpace(logOut), "\n") {
			if line == "" {
				continue
			}
			parts := strings.SplitN(line, "|", 3)
			if len(parts) == 3 {
				commits = append(commits, domain.GitCommitSummary{
					Hash:    parts[0],
					Date:    parts[1],
					Subject: parts[2],
				})
			}
		}
	}
	if commits == nil {
		commits = []domain.GitCommitSummary{}
	}

	return domain.GitStatusSnapshot{
		Available:      true,
		IsRepo:         true,
		WorkDir:        workDir,
		Branch:         branch,
		RemoteName:     remoteName,
		RemoteURL:      remoteURL,
		Clean:          len(changed) == 0,
		Ahead:          ahead,
		Behind:         behind,
		ChangedFiles:   changed,
		RecentCommits:  commits,
		OversizedFiles: oversized,
		PreviewMessage: RenderCommitMessage(rawCfg.CommitTemplate, time.Now(), len(changed)),
		Error:          statusErr,
	}
}

// FileDetail returns the Git diff and safe UTF-8 text content preview for a changed file in workDir.
func (m *Manager) FileDetail(ctx context.Context, relPath string) (domain.GitFileDetail, error) {
	workDir := m.cfgMgr.ResolveWorkDir()
	if workDir == "" {
		return domain.GitFileDetail{}, errors.New("尚未配置工作目录")
	}
	cleanRel := strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(relPath)), "/")
	if cleanRel == "" || strings.Contains(cleanRel, "..") {
		return domain.GitFileDetail{}, errors.New("非法文件路径")
	}
	fullPath := filepath.Join(workDir, filepath.FromSlash(cleanRel))
	absWork, _ := filepath.Abs(workDir)
	absFull, _ := filepath.Abs(fullPath)
	if !strings.HasPrefix(strings.ToLower(absFull), strings.ToLower(absWork)) {
		return domain.GitFileDetail{}, errors.New("文件路径越界")
	}

	detail := domain.GitFileDetail{Path: cleanRel}
	if gitBin, err := m.resolveGitBinary(); err == nil && gitBin != "" {
		if stOut, err := runGitRaw(ctx, gitBin, workDir, nil, nil, "-c", "core.quotePath=false", "status", "--porcelain", "--", cleanRel); err == nil {
			line := strings.TrimRight(string(stOut), "\r\n")
			if len(line) >= 2 {
				detail.Status = strings.TrimSpace(line[:2])
			}
		}
		if diffOut, err := runGitRaw(ctx, gitBin, workDir, nil, nil, "-c", "core.quotePath=false", "diff", "HEAD", "--", cleanRel); err == nil {
			detail.Diff = string(diffOut)
		}
	}

	st, err := os.Stat(fullPath)
	if err != nil {
		return detail, nil
	}
	if st.IsDir() {
		return detail, nil
	}
	detail.Size = st.Size()

	const maxPreview = 128 * 1024
	f, err := os.Open(fullPath)
	if err != nil {
		return detail, nil
	}
	defer f.Close()

	buf := make([]byte, maxPreview+1)
	n, _ := f.Read(buf)
	if n > maxPreview {
		detail.Truncated = true
		buf = buf[:maxPreview]
	} else {
		buf = buf[:n]
	}
	if bytes.IndexByte(buf, 0) >= 0 {
		detail.IsBinary = true
		return detail, nil
	}
	detail.Content = string(bytes.TrimPrefix(buf, []byte("\xef\xbb\xbf")))
	return detail, nil
}

// TestConnection tests remote connectivity using the saved Git config.
func (m *Manager) TestConnection(ctx context.Context) (string, error) {
	return m.TestConnectionWithConfig(ctx, m.cfgMgr.GetRawConfig().Git)
}

// TestConnectionWithConfig runs `git ls-remote --heads <target>` using draft or saved credentials without writing secrets to disk.
func (m *Manager) TestConnectionWithConfig(ctx context.Context, gitCfg config.GitSyncConfig) (string, error) {
	workDir := m.cfgMgr.ResolveWorkDir()
	if workDir == "" {
		return "", errors.New("尚未配置工作目录 (work_dir)")
	}
	gitBin, err := m.resolveGitBinary()
	if err != nil {
		return "", err
	}

	savedGit := m.cfgMgr.GetRawConfig().Git
	if gitCfg.Token == config.SecretMask {
		gitCfg.Token = savedGit.Token
	}
	if gitCfg.Password == config.SecretMask {
		gitCfg.Password = savedGit.Password
	}

	prefixArgs, extraEnv, err := buildGitAuthAndProxy(gitCfg, m.cfgMgr.ResolveProxyURL(), gitBin)
	if err != nil {
		return "", err
	}

	target := strings.TrimSpace(gitCfg.RemoteURL)
	if target == "" {
		target = strings.TrimSpace(gitCfg.RemoteName)
		if target == "" {
			target = "origin"
		}
	}

	testCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	args := append(prefixArgs, "ls-remote", "--heads", target)
	out, runErr := runGitRaw(testCtx, gitBin, workDir, extraEnv, redactGitSecrets(gitCfg), args...)
	if runErr != nil {
		return "", decorateGitError(runErr, gitCfg.AuthMode)
	}
	trimmed := strings.TrimSpace(string(out))
	count := 0
	if trimmed != "" {
		count = len(strings.Split(trimmed, "\n"))
	}
	return fmt.Sprintf("远端仓库连通与鉴权成功（读取到 %d 个分支引用）", count), nil
}

// Sync stages, checks large-file circuit breaker, commits, pulls with rebase, and pushes to remote.
func (m *Manager) Sync(ctx context.Context, customMessage string) (domain.GitSyncResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	workDir := m.cfgMgr.ResolveWorkDir()
	if workDir == "" {
		return domain.GitSyncResult{}, errors.New("尚未配置工作目录 (work_dir)")
	}
	gitBin, err := m.resolveGitBinary()
	if err != nil {
		return domain.GitSyncResult{}, err
	}

	_, _ = archiver.EnsureWorkGitIgnore(workDir)
	gitCfg := m.cfgMgr.GetRawConfig().Git

	remoteName := strings.TrimSpace(gitCfg.RemoteName)
	if remoteName == "" {
		remoteName = "origin"
	}
	branch := strings.TrimSpace(gitCfg.Branch)
	if branch == "" {
		branch = "main"
	}

	// Auto-initialize .git if workDir is a brand-new folder and remote_url is configured
	if stDir, sErr := os.Stat(filepath.Join(workDir, ".git")); sErr != nil || !stDir.IsDir() {
		if strings.TrimSpace(gitCfg.RemoteURL) == "" {
			return domain.GitSyncResult{}, errors.New("工作目录尚未初始化为 Git 仓库，请先在「Git 仓库与授权」中填写远端仓库 URL 以自动初始化")
		}
		if _, initErr := runGitSimple(ctx, gitBin, workDir, "init", "-b", branch); initErr != nil {
			if _, fbErr := runGitSimple(ctx, gitBin, workDir, "init"); fbErr != nil {
				return domain.GitSyncResult{}, fmt.Errorf("初始化 Git 仓库失败：%w", fbErr)
			}
			_, _ = runGitSimple(ctx, gitBin, workDir, "symbolic-ref", "HEAD", "refs/heads/"+branch)
		}
	}

	if err := ensureRemoteURL(ctx, gitBin, workDir, remoteName, gitCfg.RemoteURL); err != nil {
		return domain.GitSyncResult{}, err
	}

	st := m.Status(ctx)
	if !st.IsRepo {
		return domain.GitSyncResult{}, errors.New(st.Error)
	}
	if len(st.OversizedFiles) > 0 {
		names := make([]string, 0, len(st.OversizedFiles))
		for _, f := range st.OversizedFiles {
			names = append(names, fmt.Sprintf("%s (%.1f MiB)", f.Path, float64(f.Size)/(1024*1024)))
		}
		return domain.GitSyncResult{}, fmt.Errorf("触发大文件/媒体熔断保护，拒绝提交以下文件：%s", strings.Join(names, ", "))
	}

	if st.Clean && st.Ahead == 0 {
		return domain.GitSyncResult{
			Skipped: true,
			Summary: "工作区干净且无待推送提交，已自动跳过 Git 同步。",
		}, nil
	}

	var committed bool
	var commitMsg string
	changedCount := len(st.ChangedFiles)

	prefixArgs, extraEnv, err := buildGitAuthAndProxy(gitCfg, m.cfgMgr.ResolveProxyURL(), gitBin)
	if err != nil {
		return domain.GitSyncResult{}, err
	}
	redactor := redactGitSecrets(gitCfg)

	if !st.Clean {
		if _, err := runGitRaw(ctx, gitBin, workDir, extraEnv, nil, "add", "-A"); err != nil {
			return domain.GitSyncResult{}, fmt.Errorf("git add 失败：%w", err)
		}

		if stagedErr := verifyStagedFilesSafe(ctx, gitBin, workDir, gitCfg.MaxFileSizeMB); stagedErr != nil {
			_, _ = runGitRaw(context.Background(), gitBin, workDir, extraEnv, nil, "reset")
			return domain.GitSyncResult{}, stagedErr
		}

		commitMsg = strings.TrimSpace(customMessage)
		if commitMsg == "" {
			commitMsg = RenderCommitMessage(gitCfg.CommitTemplate, time.Now(), changedCount)
		}

		idName, idEmail := resolveGitIdentity(gitCfg)
		commitArgs := []string{
			"-c", "user.name=" + idName,
			"-c", "user.email=" + idEmail,
			"commit", "-m", commitMsg,
		}

		if _, err := runGitRaw(ctx, gitBin, workDir, extraEnv, nil, commitArgs...); err != nil {
			return domain.GitSyncResult{}, fmt.Errorf("git commit 失败：%w", err)
		}
		committed = true
	}

	// Only run pull --rebase if the target branch already exists on remote (supports brand-new empty GitHub repos!)
	lsBranchArgs := append(append([]string(nil), prefixArgs...), "ls-remote", "--heads", remoteName, branch)
	lsOut, lsErr := runGitRaw(ctx, gitBin, workDir, extraEnv, redactor, lsBranchArgs...)
	if lsErr != nil {
		return domain.GitSyncResult{}, decorateGitError(lsErr, gitCfg.AuthMode)
	}
	if strings.TrimSpace(string(lsOut)) != "" {
		pullArgs := append(append([]string(nil), prefixArgs...), "pull", "--rebase", remoteName, branch)
		if _, pullErr := runGitRaw(ctx, gitBin, workDir, extraEnv, redactor, pullArgs...); pullErr != nil {
			_, _ = runGitRaw(context.Background(), gitBin, workDir, nil, nil, "rebase", "--abort")
			return domain.GitSyncResult{}, fmt.Errorf("推送前 git pull --rebase 发生冲突或网络异常（已自动中止 rebase 保留本地提交）：%w", decorateGitError(pullErr, gitCfg.AuthMode))
		}
	}

	pushArgs := append(append([]string(nil), prefixArgs...), "push", "-u", remoteName, branch)
	if _, pushErr := runGitRaw(ctx, gitBin, workDir, extraEnv, redactor, pushArgs...); pushErr != nil {
		return domain.GitSyncResult{}, fmt.Errorf("git push 推送失败：%w", decorateGitError(pushErr, gitCfg.AuthMode))
	}

	hashOut, _ := runGitSimple(ctx, gitBin, workDir, "rev-parse", "--short", "HEAD")
	shortHash := strings.TrimSpace(hashOut)

	summary := fmt.Sprintf("已提交 (%s: %s) 并推送至 %s/%s", shortHash, commitMsg, remoteName, branch)
	if !committed {
		summary = fmt.Sprintf("已将本地 %d 个历史提交推送至 %s/%s (%s)", st.Ahead, remoteName, branch, shortHash)
	}

	return domain.GitSyncResult{
		Skipped:       false,
		Committed:     committed,
		Pushed:        true,
		CommitHash:    shortHash,
		CommitMessage: commitMsg,
		ChangedCount:  changedCount,
		Summary:       summary,
	}, nil
}

func ensureRemoteURL(ctx context.Context, gitBin, workDir, remoteName, configuredURL string) error {
	targetURL := strings.TrimSpace(configuredURL)
	if targetURL == "" {
		return nil
	}
	curOut, err := runGitSimple(ctx, gitBin, workDir, "remote", "get-url", remoteName)
	if err != nil {
		_, addErr := runGitSimple(ctx, gitBin, workDir, "remote", "add", remoteName, targetURL)
		return addErr
	}
	if strings.TrimSpace(curOut) != targetURL {
		_, setErr := runGitSimple(ctx, gitBin, workDir, "remote", "set-url", remoteName, targetURL)
		return setErr
	}
	return nil
}

func verifyStagedFilesSafe(ctx context.Context, gitBin, workDir string, maxMB int) error {
	maxBytes := int64(maxMB) * 1024 * 1024
	if maxBytes <= 0 {
		maxBytes = 50 * 1024 * 1024
	}
	out, err := runGitRaw(ctx, gitBin, workDir, nil, nil, "-c", "core.quotePath=false", "diff", "--cached", "--name-status")
	if err != nil {
		return err
	}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\t", 2)
		if len(parts) != 2 {
			continue
		}
		status := strings.TrimSpace(parts[0])
		rel := strings.TrimSpace(parts[1])
		if strings.HasPrefix(status, "D") {
			continue
		}
		ext := strings.ToLower(filepath.Ext(rel))
		if forbiddenGitMediaExts[ext] {
			return fmt.Errorf("熔断拦截：暂存区包含媒体/临时文件 %s", rel)
		}
		full := filepath.Join(workDir, filepath.FromSlash(rel))
		if st, err := os.Stat(full); err == nil && !st.IsDir() && st.Size() > maxBytes {
			return fmt.Errorf("熔断拦截：暂存文件 %s 体积 (%.1f MiB) 超过阈值 %d MiB", rel, float64(st.Size())/(1024*1024), maxMB)
		}
	}
	return nil
}

func resolveGitIdentity(cfg config.GitSyncConfig) (name string, email string) {
	name = strings.TrimSpace(cfg.AuthorName)
	if name == "" {
		name = strings.TrimSpace(cfg.Username)
	}
	if name == "" {
		name = "YTB Studio Deck"
	}

	email = strings.TrimSpace(cfg.AuthorEmail)
	if email == "" {
		var b strings.Builder
		for _, r := range name {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
				b.WriteRune(r)
			}
		}
		localPart := strings.Trim(b.String(), ".-_")
		if localPart == "" {
			localPart = "ytb-studio-deck"
		}
		email = localPart + "@users.noreply.github.com"
	}
	return name, email
}

func buildGitAuthAndProxy(cfg config.GitSyncConfig, globalProxy string, gitBin string) (prefixArgs []string, extraEnv []string, err error) {
	idName, idEmail := resolveGitIdentity(cfg)
	prefixArgs = []string{
		"-c", "user.name=" + idName,
		"-c", "user.email=" + idEmail,
	}
	extraEnv = []string{
		"GIT_TERMINAL_PROMPT=0",
		"GIT_AUTHOR_NAME=" + idName,
		"GIT_AUTHOR_EMAIL=" + idEmail,
		"GIT_COMMITTER_NAME=" + idName,
		"GIT_COMMITTER_EMAIL=" + idEmail,
	}

	if p := strings.TrimSpace(globalProxy); p != "" {
		prefixArgs = append(prefixArgs, "-c", "http.proxy="+p, "-c", "https.proxy="+p)
		extraEnv = append(extraEnv, "HTTP_PROXY="+p, "HTTPS_PROXY="+p, "ALL_PROXY="+p)
	}

	switch cfg.AuthMode {
	case "token":
		tok := strings.TrimSpace(cfg.Token)
		if tok == "" {
			return nil, nil, errors.New("当前选择 HTTPS Token 鉴权模式，但尚未填写 Personal Access Token")
		}
		basic := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + tok))
		prefixArgs = append(prefixArgs, "-c", "credential.helper=", "-c", "http.extraHeader=Authorization: Basic "+basic)
	case "basic":
		user := strings.TrimSpace(cfg.Username)
		pass := strings.TrimSpace(cfg.Password)
		if user == "" || pass == "" {
			return nil, nil, errors.New("当前选择 HTTPS 账号密码鉴权模式，但尚未完整填写用户名与密码")
		}
		basic := base64.StdEncoding.EncodeToString([]byte(user + ":" + pass))
		prefixArgs = append(prefixArgs, "-c", "credential.helper=", "-c", "http.extraHeader=Authorization: Basic "+basic)
	case "ssh":
		keyPath := strings.TrimSpace(cfg.SSHKeyPath)
		if keyPath == "" {
			return nil, nil, errors.New("当前选择 SSH 密钥鉴权模式，但尚未指定私钥路径")
		}
		if st, sErr := os.Stat(keyPath); sErr != nil || st.IsDir() {
			return nil, nil, fmt.Errorf("SSH 私钥文件不存在：%s", keyPath)
		}
		sshExe := resolveBundledSSH(gitBin)
		escapedSSH := strings.ReplaceAll(filepath.ToSlash(sshExe), `"`, `\"`)
		escapedKey := strings.ReplaceAll(filepath.ToSlash(keyPath), `"`, `\"`)
		sshCmd := fmt.Sprintf(`"%s" -i "%s" -o IdentitiesOnly=yes -o BatchMode=yes -o StrictHostKeyChecking=accept-new`, escapedSSH, escapedKey)
		if sshExe == "ssh" {
			sshCmd = fmt.Sprintf(`ssh -i "%s" -o IdentitiesOnly=yes -o BatchMode=yes -o StrictHostKeyChecking=accept-new`, escapedKey)
		}
		extraEnv = append(extraEnv, "GIT_SSH_COMMAND="+sshCmd)
	case "none", "system":
		// Run without extra injected auth headers
	}
	return prefixArgs, extraEnv, nil
}

func decorateGitError(err error, authMode string) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	if strings.Contains(msg, "Write access to repository not granted") || strings.Contains(msg, "returned error: 403") {
		if authMode == "token" {
			return fmt.Errorf("%s（权限提示：GitHub 返回 403 拒绝访问。若使用 Fine-grained Token [github_pat_*]，请前往 GitHub Token 设置确认：① Repository access 已勾选授权该目标仓库；② Repository permissions -> Contents 已设为 Read and write）", msg)
		}
		return fmt.Errorf("%s（权限提示：远端仓库返回 403 拒绝访问，请检查账号或密钥是否具备该仓库的读写权限）", msg)
	}
	return err
}

// resolveBundledSSH locates ssh(.exe) bundled next to portable Git (e.g. mingit/usr/bin/ssh.exe) so OS PATH is not required.
func resolveBundledSSH(gitBin string) string {
	if gitBin == "" {
		return "ssh"
	}
	gitRoot := filepath.Dir(filepath.Dir(gitBin))
	sshName := "ssh"
	if runtime.GOOS == "windows" {
		sshName = "ssh.exe"
	}
	candidates := []string{
		filepath.Join(gitRoot, "usr", "bin", sshName),
		filepath.Join(filepath.Dir(gitBin), sshName),
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	return "ssh"
}

func redactGitSecrets(cfg config.GitSyncConfig) func(string) string {
	return func(s string) string {
		if tok := strings.TrimSpace(cfg.Token); tok != "" {
			b := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + tok))
			s = strings.ReplaceAll(s, tok, "***")
			s = strings.ReplaceAll(s, b, "***")
		}
		if pass := strings.TrimSpace(cfg.Password); pass != "" {
			b := base64.StdEncoding.EncodeToString([]byte(strings.TrimSpace(cfg.Username) + ":" + pass))
			s = strings.ReplaceAll(s, pass, "***")
			s = strings.ReplaceAll(s, b, "***")
		}
		return s
	}
}

func runGitSimple(ctx context.Context, gitBin, dir string, args ...string) (string, error) {
	out, err := runGitRaw(ctx, gitBin, dir, []string{"GIT_TERMINAL_PROMPT=0"}, nil, args...)
	return string(out), err
}

func runGitRaw(ctx context.Context, gitBin, dir string, extraEnv []string, redact func(string) string, args ...string) ([]byte, error) {
	fullArgs := append([]string{"-c", "safe.directory=*"}, args...)
	cmd := exec.CommandContext(ctx, gitBin, fullArgs...)
	cmd.Dir = dir
	env := append(os.Environ(), portableGitRuntimeEnv(gitBin)...)
	cmd.Env = append(env, extraEnv...)
	procutil.HideWindow(cmd)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(stdout.String())
		}
		if msg == "" {
			msg = err.Error()
		}
		if redact != nil {
			msg = redact(msg)
		}
		return nil, errors.New(msg)
	}
	return stdout.Bytes(), nil
}

// portableGitRuntimeEnv supplies GIT_EXEC_PATH, GIT_TEMPLATE_DIR, and GIT_SSL_CAINFO when running
// portable dugite-native Git from ./data/bin/dugite on Linux/macOS without host Git installed.
func portableGitRuntimeEnv(gitBin string) []string {
	if runtime.GOOS == "windows" || gitBin == "" {
		return nil
	}
	root := filepath.Dir(filepath.Dir(gitBin))
	execPath := filepath.Join(root, "libexec", "git-core")
	st, err := os.Stat(execPath)
	if err != nil || !st.IsDir() {
		return nil
	}
	var env []string
	env = append(env, "GIT_EXEC_PATH="+execPath)
	curPath := os.Getenv("PATH")
	gitPathPrefix := filepath.Dir(gitBin) + string(os.PathListSeparator) + execPath
	if curPath != "" {
		env = append(env, "PATH="+gitPathPrefix+string(os.PathListSeparator)+curPath)
	} else {
		env = append(env, "PATH="+gitPathPrefix)
	}
	tmplDir := filepath.Join(root, "share", "git-core", "templates")
	if tst, tErr := os.Stat(tmplDir); tErr == nil && tst.IsDir() {
		env = append(env, "GIT_TEMPLATE_DIR="+tmplDir)
	}
	for _, certFile := range []string{
		"/etc/ssl/certs/ca-certificates.crt",
		filepath.Join(root, "ssl", "cacert.pem"),
	} {
		if cst, cErr := os.Stat(certFile); cErr == nil && !cst.IsDir() {
			env = append(env, "GIT_SSL_CAINFO="+certFile)
			break
		}
	}
	return env
}
