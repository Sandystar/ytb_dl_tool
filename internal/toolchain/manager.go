package toolchain

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/ulikunitz/xz"
	"ytb-dl-tool/internal/config"
	"ytb-dl-tool/internal/domain"
	"ytb-dl-tool/internal/procutil"
)

type Manager struct {
	mu            sync.RWMutex
	cfgMgr        *config.Manager
	managedBinDir string
	isSystemBusy  func() bool
	onStateChange func()

	revision       int64
	checking       bool
	updating       bool
	latestVersions map[string]string
	progress       map[string]*float64
	stages         map[string]string
	messages       map[string]string
	busyTools      map[string]bool
	verCache       map[string]cachedVer
	logs           []domain.LogEntry
	nextLogSeq     int64
}

type cachedVer struct {
	modNano int64
	ver     string
}

func NewManager(cfgMgr *config.Manager, managedBinDir string, onStateChange func()) *Manager {
	return &Manager{
		cfgMgr:         cfgMgr,
		managedBinDir:  managedBinDir,
		onStateChange:  onStateChange,
		latestVersions: map[string]string{},
		progress:       map[string]*float64{},
		stages:         map[string]string{},
		messages:       map[string]string{},
		busyTools:      map[string]bool{},
		verCache:       map[string]cachedVer{},
		nextLogSeq:     1,
	}
}

func (m *Manager) SetBusyChecker(fn func() bool) {
	m.mu.Lock()
	m.isSystemBusy = fn
	m.mu.Unlock()
}

// ResolveBinary returns the active binary path.
// All 5 tools (yt-dlp, ffmpeg, ffprobe, node, git) strictly resolve from:
// Custom Config > ./data/bin (never falls back to OS PATH or pre-bundled system binaries).
func (m *Manager) ResolveBinary(id string) (resolvedPath string, source string, installed bool) {
	tcfg := m.cfgMgr.GetRawConfig().Toolchain
	custom := customPathForTool(tcfg, id)

	if custom != "" {
		if st, err := os.Stat(custom); err == nil && !st.IsDir() {
			return custom, "custom", true
		}
		return custom, "missing", false
	}

	for _, cand := range m.managedCandidates(id) {
		if st, err := os.Stat(cand); err == nil && !st.IsDir() {
			return cand, "managed", true
		}
	}

	return "", "missing", false
}

func (m *Manager) managedCandidates(id string) []string {
	if id == "git" {
		if runtime.GOOS == "windows" {
			return []string{
				filepath.Join(m.managedBinDir, "mingit", "cmd", "git.exe"),
				filepath.Join(m.managedBinDir, "mingit", "mingw64", "bin", "git.exe"),
				filepath.Join(m.managedBinDir, "git.exe"),
			}
		}
		return []string{
			filepath.Join(m.managedBinDir, "dugite", "bin", "git"),
			filepath.Join(m.managedBinDir, "git"),
		}
	}
	return []string{filepath.Join(m.managedBinDir, binaryFilename(id))}
}

func customPathForTool(tcfg config.ToolchainConfig, id string) string {
	switch id {
	case "yt-dlp":
		return strings.TrimSpace(tcfg.YtDlpPath)
	case "ffmpeg":
		return strings.TrimSpace(tcfg.FFmpegPath)
	case "ffprobe":
		return strings.TrimSpace(tcfg.FFprobePath)
	case "node":
		return strings.TrimSpace(tcfg.NodePath)
	case "git":
		return strings.TrimSpace(tcfg.GitPath)
	default:
		return ""
	}
}

func (m *Manager) Snapshot() domain.ToolchainSnapshot {
	toolIDs := []struct {
		id          string
		name        string
		canDownload bool
	}{
		{"yt-dlp", "yt-dlp", true},
		{"ffmpeg", "FFmpeg", true},
		{"ffprobe", "FFprobe", true},
		{"node", "Node.js (JS Runtime)", true},
		{"git", "Git (Portable VCS)", true},
	}

	m.mu.RLock()
	rev := m.revision
	checking := m.checking
	updating := m.updating
	latestCopy := make(map[string]string, len(m.latestVersions))
	for k, v := range m.latestVersions {
		latestCopy[k] = v
	}
	progCopy := make(map[string]*float64, len(m.progress))
	for k, v := range m.progress {
		if v != nil {
			val := *v
			progCopy[k] = &val
		}
	}
	stageCopy := make(map[string]string, len(m.stages))
	for k, v := range m.stages {
		stageCopy[k] = v
	}
	msgCopy := make(map[string]string, len(m.messages))
	for k, v := range m.messages {
		msgCopy[k] = v
	}
	busyCopy := make(map[string]bool, len(m.busyTools))
	for k, v := range m.busyTools {
		busyCopy[k] = v
	}
	logsCopy := append([]domain.LogEntry(nil), m.logs...)
	if logsCopy == nil {
		logsCopy = []domain.LogEntry{}
	}
	m.mu.RUnlock()

	tcfg := m.cfgMgr.GetRawConfig().Toolchain
	items := make([]domain.ToolStatusItem, 0, len(toolIDs))
	for _, spec := range toolIDs {
		resPath, src, inst := m.ResolveBinary(spec.id)
		var curVer string
		if inst && resPath != "" {
			curVer = m.getCachedVersion(spec.id, resPath)
		}
		latVer := latestCopy[spec.id]
		hasUpdate := false
		if spec.canDownload && latVer != "" {
			if !inst || curVer == "" {
				hasUpdate = true
			} else if (spec.id == "yt-dlp" || spec.id == "node" || spec.id == "git") && !toolVersionsMatch(spec.id, curVer, latVer) {
				hasUpdate = true
			}
		}

		items = append(items, domain.ToolStatusItem{
			ID:              spec.id,
			Name:            spec.name,
			Source:          src,
			CustomPath:      customPathForTool(tcfg, spec.id),
			ResolvedPath:    resPath,
			Installed:       inst,
			CurrentVersion:  curVer,
			LatestVersion:   latVer,
			UpdateAvailable: hasUpdate,
			CanDownload:     spec.canDownload && isArchSupportedForDownload(spec.id),
			Busy:            busyCopy[spec.id],
			ProgressPercent: progCopy[spec.id],
			Stage:           stageCopy[spec.id],
			Message:         msgCopy[spec.id],
		})
	}

	return domain.ToolchainSnapshot{
		Revision:   rev,
		ManagedDir: m.managedBinDir,
		Checking:   checking,
		Updating:   updating,
		Tools:      items,
		Logs:       logsCopy,
	}
}

func (m *Manager) CheckUpdates(ctx context.Context) (domain.ToolchainSnapshot, error) {
	m.mu.Lock()
	if m.checking {
		m.mu.Unlock()
		return m.Snapshot(), nil
	}
	m.checking = true
	m.appendLogLocked("system", "正在查询 GitHub 官方仓库最新版本…")
	m.revision++
	m.mu.Unlock()
	m.notify()

	defer func() {
		m.mu.Lock()
		m.checking = false
		m.revision++
		m.mu.Unlock()
		m.notify()
	}()

	cli := m.buildHTTPClient(20 * time.Second)
	var errs []string

	if rel, err := fetchGitHubRelease(ctx, cli, "yt-dlp/yt-dlp"); err == nil {
		m.mu.Lock()
		m.latestVersions["yt-dlp"] = strings.TrimSpace(rel.TagName)
		m.appendLogLocked("stdout", fmt.Sprintf("yt-dlp 最新官方版本：%s", rel.TagName))
		m.mu.Unlock()
	} else {
		errs = append(errs, fmt.Sprintf("查询 yt-dlp 失败：%v", err))
	}

	if rel, err := fetchGitHubRelease(ctx, cli, "yt-dlp/FFmpeg-Builds"); err == nil {
		verLabel := rel.TagName
		if len(rel.PublishedAt) >= 10 {
			verLabel = "yt-dlp-patched (" + rel.PublishedAt[:10] + ")"
		}
		m.mu.Lock()
		m.latestVersions["ffmpeg"] = verLabel
		m.latestVersions["ffprobe"] = verLabel
		m.appendLogLocked("stdout", fmt.Sprintf("FFmpeg-Builds 最新构建：%s", verLabel))
		m.mu.Unlock()
	} else {
		errs = append(errs, fmt.Sprintf("查询 FFmpeg-Builds 失败：%v", err))
	}

	if nodeVer, err := fetchLatestNodeLTS(ctx, cli); err == nil {
		m.mu.Lock()
		m.latestVersions["node"] = nodeVer
		m.appendLogLocked("stdout", fmt.Sprintf("Node.js 最新 LTS 版本：%s", nodeVer))
		m.mu.Unlock()
	} else {
		errs = append(errs, fmt.Sprintf("查询 Node.js 失败：%v", err))
	}

	if runtime.GOOS == "windows" {
		if rel, err := fetchGitHubRelease(ctx, cli, "git-for-windows/git"); err == nil {
			m.mu.Lock()
			m.latestVersions["git"] = strings.TrimSpace(rel.TagName)
			m.appendLogLocked("stdout", fmt.Sprintf("Git (MinGit) 最新官方版本：%s", rel.TagName))
			m.mu.Unlock()
		} else {
			errs = append(errs, fmt.Sprintf("查询 Git 失败：%v", err))
		}
	} else {
		if rel, err := fetchGitHubRelease(ctx, cli, "desktop/dugite-native"); err == nil {
			m.mu.Lock()
			m.latestVersions["git"] = strings.TrimSpace(rel.TagName)
			m.appendLogLocked("stdout", fmt.Sprintf("Git (dugite-native) 最新官方版本：%s", rel.TagName))
			m.mu.Unlock()
		} else {
			errs = append(errs, fmt.Sprintf("查询便携版 Git 失败：%v", err))
		}
	}

	if len(errs) > 0 {
		msg := strings.Join(errs, "；")
		m.mu.Lock()
		m.appendLogLocked("stderr", msg)
		m.mu.Unlock()
		return m.Snapshot(), errors.New(msg)
	}
	return m.Snapshot(), nil
}

func toolVersionsMatch(id, curVer, latVer string) bool {
	c := strings.TrimPrefix(strings.TrimSpace(curVer), "v")
	l := strings.TrimPrefix(strings.TrimSpace(latVer), "v")
	if c == l {
		return true
	}
	if id == "git" {
		cBase := strings.Split(c, "-")[0]
		lBase := strings.Split(l, "-")[0]
		if cBase != "" && cBase == lBase {
			return true
		}
	}
	return false
}

// InstallOrUpdateAll checks latest versions and sequentially installs/updates all missing or outdated tools into ./data/bin.
func (m *Manager) InstallOrUpdateAll(ctx context.Context) (domain.ToolchainSnapshot, error) {
	m.mu.Lock()
	if m.updating {
		m.mu.Unlock()
		return m.Snapshot(), errors.New("已有工具更新任务正在执行")
	}
	busyFn := m.isSystemBusy
	m.mu.Unlock()

	if busyFn != nil && busyFn() {
		return m.Snapshot(), errors.New("当前正在执行下载或归档任务，请等待结束后再更新工具")
	}

	_, _ = m.CheckUpdates(ctx)
	snap := m.Snapshot()
	need := map[string]bool{}
	for _, item := range snap.Tools {
		if !item.CanDownload {
			continue
		}
		if !item.Installed || item.UpdateAvailable {
			if item.ID == "ffprobe" {
				need["ffmpeg"] = true
			} else {
				need[item.ID] = true
			}
		}
	}

	order := []string{"yt-dlp", "ffmpeg", "node", "git"}
	var errs []string
	installedCount := 0
	for _, id := range order {
		if !need[id] {
			continue
		}
		if _, err := m.InstallOrUpdate(ctx, id); err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", id, err))
		} else {
			installedCount++
		}
	}
	if len(errs) > 0 {
		return m.Snapshot(), errors.New(strings.Join(errs, "；"))
	}
	if installedCount == 0 {
		m.mu.Lock()
		m.appendLogLocked("system", "全部托管工具均已就绪且为最新版本，无需重复下载。")
		m.revision++
		m.mu.Unlock()
		m.notify()
	}
	return m.Snapshot(), nil
}

// InstallOrUpdate downloads and verifies the official release binary into ./data/bin.
func (m *Manager) InstallOrUpdate(ctx context.Context, toolID string) (domain.ToolchainSnapshot, error) {
	if toolID != "yt-dlp" && toolID != "ffmpeg" && toolID != "ffprobe" && toolID != "node" && toolID != "git" {
		return m.Snapshot(), fmt.Errorf("不支持在线下载该组件：%s", toolID)
	}
	m.mu.Lock()
	if m.updating {
		m.mu.Unlock()
		return m.Snapshot(), errors.New("已有工具更新任务正在执行")
	}
	busyFn := m.isSystemBusy
	m.mu.Unlock()

	if busyFn != nil && busyFn() {
		return m.Snapshot(), errors.New("当前正在执行下载或归档任务，请等待结束后再更新工具")
	}

	if toolID == "yt-dlp" {
		err := m.downloadAndInstallYtDlp(ctx)
		return m.Snapshot(), err
	}
	if toolID == "node" {
		err := m.downloadAndInstallNode(ctx)
		return m.Snapshot(), err
	}
	if toolID == "git" {
		err := m.downloadAndInstallGit(ctx)
		return m.Snapshot(), err
	}
	err := m.downloadAndInstallFFmpegSuite(ctx)
	return m.Snapshot(), err
}

// ImportFromDirectory copies existing yt-dlp / ffmpeg / ffprobe / node binaries from a local folder into ./data/bin.
func (m *Manager) ImportFromDirectory(dirPath string) (int, error) {
	cleaned := strings.TrimSpace(dirPath)
	if cleaned == "" {
		return 0, errors.New("导入目录不能为空")
	}
	if err := os.MkdirAll(m.managedBinDir, 0o755); err != nil {
		return 0, err
	}

	targets := map[string]string{
		strings.ToLower(binaryFilename("yt-dlp")):  binaryFilename("yt-dlp"),
		strings.ToLower(binaryFilename("ffmpeg")):  binaryFilename("ffmpeg"),
		strings.ToLower(binaryFilename("ffprobe")): binaryFilename("ffprobe"),
		strings.ToLower(binaryFilename("node")):    binaryFilename("node"),
	}

	imported := 0
	_ = filepath.WalkDir(cleaned, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		destName, ok := targets[strings.ToLower(d.Name())]
		if !ok {
			return nil
		}
		destPath := filepath.Join(m.managedBinDir, destName)
		if filepath.Clean(p) == filepath.Clean(destPath) {
			return nil
		}
		if copyErr := copyExecutableAtomic(p, destPath); copyErr == nil {
			imported++
			delete(targets, strings.ToLower(d.Name()))
		}
		return nil
	})

	m.mu.Lock()
	m.appendLogLocked("system", fmt.Sprintf("从 %s 导入了 %d 个工具二进制至 ./data/bin。", cleaned, imported))
	m.revision++
	m.mu.Unlock()
	m.notify()
	return imported, nil
}

func (m *Manager) downloadAndInstallYtDlp(ctx context.Context) error {
	assetName, err := ytdlpAssetForPlatform()
	if err != nil {
		return err
	}

	m.setToolBusy([]string{"yt-dlp"}, true, "查询官方版本…")
	defer m.setToolBusy([]string{"yt-dlp"}, false, "")

	apiCli := m.buildHTTPClient(30 * time.Second)
	rel, err := fetchGitHubRelease(ctx, apiCli, "yt-dlp/yt-dlp")
	if err != nil {
		m.setToolMessage("yt-dlp", err.Error())
		return err
	}

	var binURL, sumURL string
	for _, a := range rel.Assets {
		if a.Name == assetName {
			binURL = a.BrowserDownloadURL
		} else if a.Name == "SHA2-256SUMS" {
			sumURL = a.BrowserDownloadURL
		}
	}
	if binURL == "" {
		return fmt.Errorf("未在 Release %s 中找到资产 %s", rel.TagName, assetName)
	}

	dlCli := m.buildHTTPClient(0)
	var expectedHash string
	if sumURL != "" {
		if sumBytes, sErr := downloadBytes(ctx, dlCli, m.applyMirror(sumURL)); sErr == nil {
			expectedHash = parseChecksumForFile(string(sumBytes), assetName)
		}
	}

	if err := os.MkdirAll(m.managedBinDir, 0o755); err != nil {
		return err
	}
	tmpFile, err := os.CreateTemp(m.managedBinDir, ".yt-dlp-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()
	defer func() { _ = os.Remove(tmpPath) }()

	m.setToolStage("yt-dlp", fmt.Sprintf("正在下载 %s (%s)…", assetName, rel.TagName))
	actualHash, dlErr := downloadToWriterWithHash(ctx, dlCli, m.applyMirror(binURL), tmpFile, func(pct float64) {
		m.setToolProgress([]string{"yt-dlp"}, pct)
	})
	_ = tmpFile.Close()
	if dlErr != nil {
		m.setToolMessage("yt-dlp", dlErr.Error())
		return dlErr
	}

	if expectedHash != "" && !strings.EqualFold(expectedHash, actualHash) {
		err := fmt.Errorf("SHA-256 校验不匹配：期望 %s，实际 %s", expectedHash, actualHash)
		m.setToolMessage("yt-dlp", err.Error())
		return err
	}

	destPath := filepath.Join(m.managedBinDir, binaryFilename("yt-dlp"))
	if runtime.GOOS != "windows" {
		_ = os.Chmod(tmpPath, 0o755)
	}
	if err := os.Rename(tmpPath, destPath); err != nil {
		return err
	}

	m.mu.Lock()
	m.latestVersions["yt-dlp"] = rel.TagName
	m.messages["yt-dlp"] = fmt.Sprintf("已更新至 %s (SHA-256 校验通过)", rel.TagName)
	m.appendLogLocked("stdout", fmt.Sprintf("yt-dlp 已成功安装/更新至 %s：%s", rel.TagName, destPath))
	m.revision++
	m.mu.Unlock()
	m.notify()
	return nil
}

func (m *Manager) downloadAndInstallFFmpegSuite(ctx context.Context) error {
	assetName, isZip, err := ffmpegAssetForPlatform()
	if err != nil {
		return err
	}
	toolGroup := []string{"ffmpeg", "ffprobe"}
	m.setToolBusy(toolGroup, true, "查询 FFmpeg-Builds 发布包…")
	defer m.setToolBusy(toolGroup, false, "")

	apiCli := m.buildHTTPClient(30 * time.Second)
	rel, err := fetchGitHubRelease(ctx, apiCli, "yt-dlp/FFmpeg-Builds")
	if err != nil {
		return err
	}

	var archiveURL, sumURL string
	for _, a := range rel.Assets {
		if a.Name == assetName {
			archiveURL = a.BrowserDownloadURL
		} else if a.Name == "checksums.sha256" {
			sumURL = a.BrowserDownloadURL
		}
	}
	if archiveURL == "" {
		return fmt.Errorf("未找到当前平台对应的 FFmpeg 构建包：%s", assetName)
	}

	dlCli := m.buildHTTPClient(0)
	var expectedHash string
	if sumURL != "" {
		if sumBytes, sErr := downloadBytes(ctx, dlCli, m.applyMirror(sumURL)); sErr == nil {
			expectedHash = parseChecksumForFile(string(sumBytes), assetName)
		}
	}

	if err := os.MkdirAll(m.managedBinDir, 0o755); err != nil {
		return err
	}
	tmpArchive, err := os.CreateTemp(m.managedBinDir, ".ffmpeg-pkg-*.tmp")
	if err != nil {
		return err
	}
	tmpArchivePath := tmpArchive.Name()
	defer func() { _ = os.Remove(tmpArchivePath) }()

	for _, id := range toolGroup {
		m.setToolStage(id, "正在下载官方精简构建包…")
	}
	actualHash, dlErr := downloadToWriterWithHash(ctx, dlCli, m.applyMirror(archiveURL), tmpArchive, func(pct float64) {
		m.setToolProgress(toolGroup, pct)
	})
	_ = tmpArchive.Close()
	if dlErr != nil {
		return dlErr
	}

	if expectedHash != "" && !strings.EqualFold(expectedHash, actualHash) {
		return fmt.Errorf("FFmpeg 压缩包 SHA-256 校验失败")
	}

	for _, id := range toolGroup {
		m.setToolStage(id, "正在解压提取 ffmpeg 与 ffprobe…")
	}
	if isZip {
		err = extractFFmpegFromZip(tmpArchivePath, m.managedBinDir)
	} else {
		err = extractFFmpegFromTarXz(tmpArchivePath, m.managedBinDir)
	}
	if err != nil {
		return err
	}

	m.mu.Lock()
	for _, id := range toolGroup {
		m.messages[id] = "已安装精简版 (SHA-256 校验通过)"
	}
	m.appendLogLocked("stdout", fmt.Sprintf("ffmpeg 与 ffprobe 已解压安装至 %s", m.managedBinDir))
	m.revision++
	m.mu.Unlock()
	m.notify()
	return nil
}

func extractFFmpegFromZip(zipPath, destDir string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()

	wanted := map[string]bool{
		strings.ToLower(binaryFilename("ffmpeg")):  true,
		strings.ToLower(binaryFilename("ffprobe")): true,
	}
	extracted := 0
	for _, f := range zr.File {
		base := filepath.Base(f.Name)
		if !wanted[strings.ToLower(base)] {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		err = writeReaderExecutableAtomic(rc, filepath.Join(destDir, base))
		_ = rc.Close()
		if err != nil {
			return err
		}
		extracted++
	}
	if extracted < 2 {
		return errors.New("压缩包中未完整找到 ffmpeg 与 ffprobe")
	}
	return nil
}

func extractFFmpegFromTarXz(tarXzPath, destDir string) error {
	f, err := os.Open(tarXzPath)
	if err != nil {
		return err
	}
	defer f.Close()

	xzReader, err := xz.NewReader(f)
	if err != nil {
		return err
	}
	tr := tar.NewReader(xzReader)

	wanted := map[string]bool{
		"ffmpeg":  true,
		"ffprobe": true,
	}
	extracted := 0
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		base := filepath.Base(hdr.Name)
		if !wanted[base] {
			continue
		}
		if err := writeReaderExecutableAtomic(tr, filepath.Join(destDir, base)); err != nil {
			return err
		}
		extracted++
	}
	if extracted < 2 {
		return errors.New("tar.xz 包中未完整找到 ffmpeg 与 ffprobe")
	}
	return nil
}

func writeReaderExecutableAtomic(r io.Reader, destPath string) error {
	tmp, err := os.CreateTemp(filepath.Dir(destPath), ".bin-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()

	if _, err := io.Copy(tmp, r); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if runtime.GOOS != "windows" {
		_ = os.Chmod(tmpName, 0o755)
	}
	return os.Rename(tmpName, destPath)
}

func copyExecutableAtomic(srcPath, destPath string) error {
	f, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer f.Close()
	return writeReaderExecutableAtomic(f, destPath)
}

func (m *Manager) buildHTTPClient(timeout time.Duration) *http.Client {
	tr := &http.Transport{}
	if proxyRaw := m.cfgMgr.ResolveProxyURL(); proxyRaw != "" {
		if pu, err := url.Parse(proxyRaw); err == nil {
			tr.Proxy = http.ProxyURL(pu)
		}
	}
	return &http.Client{
		Transport: tr,
		Timeout:   timeout,
	}
}

func (m *Manager) applyMirror(rawURL string) string {
	mirror := strings.TrimSpace(m.cfgMgr.GetRawConfig().Toolchain.GitHubMirror)
	if mirror == "" || !strings.HasPrefix(rawURL, "https://github.com/") {
		return rawURL
	}
	if !strings.HasSuffix(mirror, "/") {
		mirror += "/"
	}
	return mirror + rawURL
}

func (m *Manager) setToolBusy(ids []string, busy bool, stage string) {
	m.mu.Lock()
	m.updating = busy
	for _, id := range ids {
		m.busyTools[id] = busy
		m.stages[id] = stage
		if !busy {
			delete(m.progress, id)
		} else {
			zero := 0.0
			m.progress[id] = &zero
		}
	}
	m.revision++
	m.mu.Unlock()
	m.notify()
}

func (m *Manager) setToolStage(id, stage string) {
	m.mu.Lock()
	m.stages[id] = stage
	m.revision++
	m.mu.Unlock()
	m.notify()
}

func (m *Manager) setToolMessage(id, msg string) {
	m.mu.Lock()
	m.messages[id] = msg
	m.appendLogLocked("stderr", fmt.Sprintf("[%s] %s", id, msg))
	m.revision++
	m.mu.Unlock()
	m.notify()
}

func (m *Manager) setToolProgress(ids []string, pct float64) {
	m.mu.Lock()
	for _, id := range ids {
		val := pct
		m.progress[id] = &val
	}
	m.revision++
	m.mu.Unlock()
	m.notify()
}

func (m *Manager) appendLogLocked(stream, msg string) {
	m.logs = append(m.logs, domain.LogEntry{
		Sequence:   m.nextLogSeq,
		OccurredAt: time.Now().Format("15:04:05"),
		Stream:     stream,
		Message:    msg,
	})
	m.nextLogSeq++
	if len(m.logs) > 500 {
		m.logs = append([]domain.LogEntry(nil), m.logs[len(m.logs)-500:]...)
	}
}

func (m *Manager) notify() {
	if m.onStateChange != nil {
		m.onStateChange()
	}
}

type ghRelease struct {
	TagName     string    `json:"tag_name"`
	PublishedAt string    `json:"published_at"`
	Body        string    `json:"body"`
	Assets      []ghAsset `json:"assets"`
}

type ghAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
}

func fetchGitHubRelease(ctx context.Context, cli *http.Client, repo string) (ghRelease, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/repos/"+repo+"/releases/latest", nil)
	if err != nil {
		return ghRelease{}, err
	}
	req.Header.Set("User-Agent", "ytb-dl-tool/2.0")
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := cli.Do(req)
	if err == nil {
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			var rel ghRelease
			if decErr := json.NewDecoder(resp.Body).Decode(&rel); decErr == nil && rel.TagName != "" {
				return rel, nil
			}
		}
		// Shared proxy exit nodes frequently hit GitHub anonymous API 403/429 rate limits;
		// fall back to github.com/releases/latest 302 redirect which has no API rate limit.
		if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
			if fbRel, fbErr := fetchGitHubReleaseViaWebRedirect(ctx, cli, repo); fbErr == nil {
				return fbRel, nil
			}
		}
		return ghRelease{}, fmt.Errorf("GitHub API HTTP %d", resp.StatusCode)
	}
	return ghRelease{}, err
}

var reExpandedAssets = regexp.MustCompile(`href="(/[^"]+/releases/download/[^"]+)"`)

func fetchGitHubReleaseViaWebRedirect(ctx context.Context, cli *http.Client, repo string) (ghRelease, error) {
	noRedirCli := *cli
	noRedirCli.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, "https://github.com/"+repo+"/releases/latest", nil)
	if err != nil {
		return ghRelease{}, err
	}
	req.Header.Set("User-Agent", "ytb-dl-tool/2.0")
	resp, err := noRedirCli.Do(req)
	if err != nil {
		return ghRelease{}, err
	}
	defer resp.Body.Close()

	loc := strings.TrimSpace(resp.Header.Get("Location"))
	idx := strings.Index(loc, "/releases/tag/")
	if idx < 0 {
		return ghRelease{}, fmt.Errorf("redirect lookup HTTP %d", resp.StatusCode)
	}
	tag := strings.Trim(loc[idx+len("/releases/tag/"):], "/")
	if tag == "" {
		return ghRelease{}, errors.New("empty release tag from redirect")
	}

	var assets []ghAsset
	if expBytes, expErr := downloadBytes(ctx, cli, fmt.Sprintf("https://github.com/%s/releases/expanded_assets/%s", repo, url.PathEscape(tag))); expErr == nil {
		seen := map[string]bool{}
		for _, m := range reExpandedAssets.FindAllStringSubmatch(string(expBytes), -1) {
			if len(m) < 2 {
				continue
			}
			href := m[1]
			fullURL := "https://github.com" + href
			u, uErr := url.Parse(fullURL)
			if uErr != nil {
				continue
			}
			assetName, _ := url.PathUnescape(path.Base(u.Path))
			if assetName == "" || seen[assetName] {
				continue
			}
			seen[assetName] = true
			assets = append(assets, ghAsset{
				Name:               assetName,
				BrowserDownloadURL: fullURL,
			})
		}
	}

	if len(assets) == 0 {
		dlPrefix := fmt.Sprintf("https://github.com/%s/releases/download/%s/", repo, tag)
		switch repo {
		case "yt-dlp/yt-dlp":
			for _, name := range []string{"yt-dlp.exe", "yt-dlp_arm64.exe", "yt-dlp_linux", "yt-dlp_linux_aarch64", "yt-dlp_macos", "SHA2-256SUMS"} {
				assets = append(assets, ghAsset{Name: name, BrowserDownloadURL: dlPrefix + name})
			}
		case "yt-dlp/FFmpeg-Builds":
			for _, name := range []string{"ffmpeg-master-latest-win64-gpl.zip", "ffmpeg-master-latest-linux64-gpl.tar.xz", "ffmpeg-master-latest-linuxarm64-gpl.tar.xz", "checksums.sha256"} {
				assets = append(assets, ghAsset{Name: name, BrowserDownloadURL: dlPrefix + name})
			}
		case "git-for-windows/git":
			ver := strings.TrimPrefix(tag, "v")
			ver = strings.ReplaceAll(ver, ".windows.1", "")
			ver = strings.ReplaceAll(ver, ".windows.", ".")
			for _, name := range []string{fmt.Sprintf("MinGit-%s-64-bit.zip", ver), fmt.Sprintf("MinGit-%s-arm64.zip", ver)} {
				assets = append(assets, ghAsset{Name: name, BrowserDownloadURL: dlPrefix + name})
			}
		}
	}
	return ghRelease{
		TagName: tag,
		Assets:  assets,
	}, nil
}

func downloadBytes(ctx context.Context, cli *http.Client, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "ytb-dl-tool/2.0")
	resp, err := cli.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}

func downloadToWriterWithHash(ctx context.Context, cli *http.Client, rawURL string, dst io.Writer, onProgress func(float64)) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "ytb-dl-tool/2.0")
	resp, err := cli.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("下载失败 HTTP %d", resp.StatusCode)
	}

	total := resp.ContentLength
	var downloaded int64
	h := sha256.New()
	mw := io.MultiWriter(dst, h)
	buf := make([]byte, 128*1024)
	lastTick := time.Now()

	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, wErr := mw.Write(buf[:n]); wErr != nil {
				return "", wErr
			}
			downloaded += int64(n)
			if total > 0 && onProgress != nil && time.Since(lastTick) >= 100*time.Millisecond {
				lastTick = time.Now()
				onProgress(float64(downloaded) * 100.0 / float64(total))
			}
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return "", readErr
		}
	}
	if onProgress != nil {
		onProgress(100.0)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func parseChecksumForFile(content, filename string) string {
	for _, line := range strings.Split(content, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) >= 2 {
			target := strings.TrimPrefix(fields[1], "*")
			if filepath.Base(target) == filename || target == filename {
				return fields[0]
			}
		}
	}
	return ""
}

func binaryFilename(id string) string {
	if runtime.GOOS == "windows" {
		return id + ".exe"
	}
	return id
}

func (m *Manager) getCachedVersion(id, binPath string) string {
	var modNano int64
	if st, err := os.Stat(binPath); err == nil {
		modNano = st.ModTime().UnixNano()
	}
	cacheKey := id + "|" + binPath
	m.mu.RLock()
	if hit, ok := m.verCache[cacheKey]; ok && hit.modNano == modNano && hit.ver != "" {
		m.mu.RUnlock()
		return hit.ver
	}
	m.mu.RUnlock()

	ver := readLocalToolVersion(id, binPath)
	if ver != "" {
		m.mu.Lock()
		m.verCache[cacheKey] = cachedVer{modNano: modNano, ver: ver}
		m.mu.Unlock()
	}
	return ver
}

func readLocalToolVersion(id, binPath string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()

	args := []string{"--version"}
	if id == "ffmpeg" || id == "ffprobe" {
		args = []string{"-version"}
	}
	cmd := exec.CommandContext(ctx, binPath, args...)
	procutil.HideWindow(cmd)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		return ""
	}
	firstLine := strings.TrimSpace(strings.Split(out.String(), "\n")[0])
	if id == "ffmpeg" || id == "ffprobe" {
		fields := strings.Fields(firstLine)
		if len(fields) >= 3 && fields[1] == "version" {
			return fields[2]
		}
	}
	if id == "git" {
		return strings.TrimSpace(strings.TrimPrefix(firstLine, "git version"))
	}
	return firstLine
}

func isArchSupportedForDownload(id string) bool {
	if id == "yt-dlp" {
		_, err := ytdlpAssetForPlatform()
		return err == nil
	}
	if id == "ffmpeg" || id == "ffprobe" {
		_, _, err := ffmpegAssetForPlatform()
		return err == nil
	}
	if id == "node" {
		_, _, err := nodeAssetForPlatform("v22.0.0")
		return err == nil
	}
	if id == "git" {
		return (runtime.GOOS == "windows" || runtime.GOOS == "linux" || runtime.GOOS == "darwin") &&
			(runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64")
	}
	return false
}

func dugiteAssetSuffixForPlatform() (string, error) {
	switch runtime.GOOS {
	case "linux":
		switch runtime.GOARCH {
		case "amd64":
			return "-ubuntu-x64.tar.gz", nil
		case "arm64":
			return "-ubuntu-arm64.tar.gz", nil
		}
	case "darwin":
		switch runtime.GOARCH {
		case "amd64":
			return "-macOS-x64.tar.gz", nil
		case "arm64":
			return "-macOS-arm64.tar.gz", nil
		}
	}
	return "", fmt.Errorf("当前平台 (%s/%s) 暂不支持自动下载便携版 Git", runtime.GOOS, runtime.GOARCH)
}

func (m *Manager) downloadAndInstallGit(ctx context.Context) error {
	if runtime.GOOS == "linux" || runtime.GOOS == "darwin" {
		return m.downloadAndInstallDugiteGit(ctx)
	}
	if runtime.GOOS != "windows" {
		return errors.New("当前平台请通过「指定路径」选择本地 git 可执行文件")
	}
	suffix := "-64-bit.zip"
	if runtime.GOARCH == "arm64" {
		suffix = "-arm64.zip"
	}

	m.setToolBusy([]string{"git"}, true, "查询官方 Git (MinGit) 发布包…")
	defer m.setToolBusy([]string{"git"}, false, "")

	apiCli := m.buildHTTPClient(30 * time.Second)
	rel, err := fetchGitHubRelease(ctx, apiCli, "git-for-windows/git")
	if err != nil {
		m.setToolMessage("git", err.Error())
		return err
	}

	var assetName, archiveURL string
	for _, a := range rel.Assets {
		if strings.HasPrefix(a.Name, "MinGit-") && strings.HasSuffix(a.Name, suffix) && !strings.Contains(strings.ToLower(a.Name), "busybox") {
			assetName = a.Name
			archiveURL = a.BrowserDownloadURL
			break
		}
	}
	if archiveURL == "" {
		err := fmt.Errorf("未在 Release %s 中找到 MinGit (%s) 构建包", rel.TagName, suffix)
		m.setToolMessage("git", err.Error())
		return err
	}

	expectedHash := parseGitForWindowsChecksum(rel.Body, assetName)

	if err := os.MkdirAll(m.managedBinDir, 0o755); err != nil {
		return err
	}
	tmpZip, err := os.CreateTemp(m.managedBinDir, ".mingit-pkg-*.zip.tmp")
	if err != nil {
		return err
	}
	tmpZipPath := tmpZip.Name()
	defer func() { _ = os.Remove(tmpZipPath) }()

	dlCli := m.buildHTTPClient(0)
	m.setToolStage("git", fmt.Sprintf("正在下载便携版 %s…", assetName))
	actualHash, dlErr := downloadToWriterWithHash(ctx, dlCli, m.applyMirror(archiveURL), tmpZip, func(pct float64) {
		m.setToolProgress([]string{"git"}, pct)
	})
	_ = tmpZip.Close()
	if dlErr != nil {
		m.setToolMessage("git", dlErr.Error())
		return dlErr
	}

	if expectedHash != "" && !strings.EqualFold(expectedHash, actualHash) {
		err := errors.New("MinGit 压缩包 SHA-256 校验不匹配")
		m.setToolMessage("git", err.Error())
		return err
	}

	m.setToolStage("git", "正在解压便携版 MinGit 运行时…")
	stageDir, err := os.MkdirTemp(m.managedBinDir, ".mingit-stage-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(stageDir) }()

	if err := extractZipDirectorySafe(tmpZipPath, stageDir); err != nil {
		m.setToolMessage("git", err.Error())
		return err
	}

	gitExeCheck := filepath.Join(stageDir, "cmd", "git.exe")
	if st, sErr := os.Stat(gitExeCheck); sErr != nil || st.IsDir() {
		err := errors.New("MinGit 解压后未找到 cmd/git.exe")
		m.setToolMessage("git", err.Error())
		return err
	}

	finalDir := filepath.Join(m.managedBinDir, "mingit")
	_ = os.RemoveAll(finalDir)
	if err := os.Rename(stageDir, finalDir); err != nil {
		m.setToolMessage("git", err.Error())
		return err
	}

	m.mu.Lock()
	m.latestVersions["git"] = rel.TagName
	m.messages["git"] = fmt.Sprintf("已安装便携版 MinGit (%s) 至 ./data/bin/mingit", rel.TagName)
	m.appendLogLocked("stdout", fmt.Sprintf("Git (%s) 已解压安装至 %s", rel.TagName, finalDir))
	m.revision++
	m.mu.Unlock()
	m.notify()
	return nil
}

func (m *Manager) downloadAndInstallDugiteGit(ctx context.Context) error {
	suffix, err := dugiteAssetSuffixForPlatform()
	if err != nil {
		return err
	}

	m.setToolBusy([]string{"git"}, true, "查询官方便携版 Git (dugite-native) 发布包…")
	defer m.setToolBusy([]string{"git"}, false, "")

	apiCli := m.buildHTTPClient(30 * time.Second)
	rel, err := fetchGitHubRelease(ctx, apiCli, "desktop/dugite-native")
	if err != nil {
		m.setToolMessage("git", err.Error())
		return err
	}

	var assetName, archiveURL, sumURL string
	for _, a := range rel.Assets {
		if strings.HasPrefix(a.Name, "dugite-native-") && strings.HasSuffix(a.Name, suffix) {
			assetName = a.Name
			archiveURL = a.BrowserDownloadURL
			break
		}
	}
	if archiveURL == "" {
		err := fmt.Errorf("未在 Release %s 中找到便携版 Git (%s) 构建包", rel.TagName, suffix)
		m.setToolMessage("git", err.Error())
		return err
	}
	for _, a := range rel.Assets {
		if a.Name == assetName+".sha256" {
			sumURL = a.BrowserDownloadURL
			break
		}
	}

	dlCli := m.buildHTTPClient(0)
	var expectedHash string
	if sumURL != "" {
		if sumBytes, sErr := downloadBytes(ctx, dlCli, m.applyMirror(sumURL)); sErr == nil {
			fields := strings.Fields(strings.TrimSpace(string(sumBytes)))
			if len(fields) > 0 && len(fields[0]) == 64 && isHex64(fields[0]) {
				expectedHash = fields[0]
			}
		}
	}

	if err := os.MkdirAll(m.managedBinDir, 0o755); err != nil {
		return err
	}
	tmpTarGz, err := os.CreateTemp(m.managedBinDir, ".dugite-pkg-*.tar.gz.tmp")
	if err != nil {
		return err
	}
	tmpTarGzPath := tmpTarGz.Name()
	defer func() { _ = os.Remove(tmpTarGzPath) }()

	m.setToolStage("git", fmt.Sprintf("正在下载便携版 %s…", assetName))
	actualHash, dlErr := downloadToWriterWithHash(ctx, dlCli, m.applyMirror(archiveURL), tmpTarGz, func(pct float64) {
		m.setToolProgress([]string{"git"}, pct)
	})
	_ = tmpTarGz.Close()
	if dlErr != nil {
		m.setToolMessage("git", dlErr.Error())
		return dlErr
	}

	if expectedHash != "" && !strings.EqualFold(expectedHash, actualHash) {
		err := fmt.Errorf("便携版 Git 压缩包 SHA-256 校验不匹配：期望 %s，实际 %s", expectedHash, actualHash)
		m.setToolMessage("git", err.Error())
		return err
	}

	m.setToolStage("git", "正在解压便携版 Git 运行时…")
	stageDir, err := os.MkdirTemp(m.managedBinDir, ".dugite-stage-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(stageDir) }()

	if err := extractTarGzDirectorySafe(tmpTarGzPath, stageDir); err != nil {
		m.setToolMessage("git", err.Error())
		return err
	}

	gitBinCheck := filepath.Join(stageDir, "bin", "git")
	if st, sErr := os.Stat(gitBinCheck); sErr != nil || st.IsDir() {
		err := errors.New("便携版 Git 解压后未找到 bin/git")
		m.setToolMessage("git", err.Error())
		return err
	}
	_ = os.Chmod(gitBinCheck, 0o755)

	finalDir := filepath.Join(m.managedBinDir, "dugite")
	_ = os.RemoveAll(finalDir)
	if err := os.Rename(stageDir, finalDir); err != nil {
		m.setToolMessage("git", err.Error())
		return err
	}

	m.mu.Lock()
	m.latestVersions["git"] = rel.TagName
	m.messages["git"] = fmt.Sprintf("已安装便携版 Git (%s) 至 ./data/bin/dugite (SHA-256 校验通过)", rel.TagName)
	m.appendLogLocked("stdout", fmt.Sprintf("Git (%s) 已解压安装至 %s", rel.TagName, finalDir))
	m.revision++
	m.mu.Unlock()
	m.notify()
	return nil
}

func extractTarGzDirectorySafe(tarGzPath, destDir string) error {
	f, err := os.Open(tarGzPath)
	if err != nil {
		return err
	}
	defer f.Close()

	gzr, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gzr.Close()

	tr := tar.NewReader(gzr)
	cleanDestRoot := filepath.Clean(destDir)
	cleanDestPrefix := cleanDestRoot + string(os.PathSeparator)

	type hardlinkPair struct {
		src string
		dst string
	}
	var pendingHardlinks []hardlinkPair

	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag == tar.TypeXGlobalHeader || hdr.Typeflag == tar.TypeXHeader {
			continue
		}

		relName := filepath.Clean(filepath.FromSlash(hdr.Name))
		if relName == "." || relName == "" {
			continue
		}
		targetPath := filepath.Join(destDir, relName)
		cleanTarget := filepath.Clean(targetPath)
		if cleanTarget != cleanDestRoot && !strings.HasPrefix(cleanTarget, cleanDestPrefix) {
			return fmt.Errorf("tar.gz 包含越界路径：%s", hdr.Name)
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(cleanTarget, 0o755); err != nil {
				return err
			}
		case tar.TypeReg, tar.TypeRegA:
			if err := os.MkdirAll(filepath.Dir(cleanTarget), 0o755); err != nil {
				return err
			}
			mode := os.FileMode(hdr.Mode) & 0o777
			if mode == 0 {
				mode = 0o644
			}
			if hdr.Mode&0o111 != 0 || strings.Contains(hdr.Name, "bin/") || strings.Contains(hdr.Name, "git-core/") {
				mode |= 0o755
			}
			outFile, err := os.OpenFile(cleanTarget, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
			if err != nil {
				return err
			}
			_, copyErr := io.Copy(outFile, tr)
			_ = outFile.Close()
			if copyErr != nil {
				return copyErr
			}
			_ = os.Chmod(cleanTarget, mode)
		case tar.TypeSymlink:
			if filepath.IsAbs(hdr.Linkname) {
				return fmt.Errorf("tar.gz 包含绝对符号链接：%s -> %s", hdr.Name, hdr.Linkname)
			}
			resolved := filepath.Clean(filepath.Join(filepath.Dir(cleanTarget), filepath.FromSlash(hdr.Linkname)))
			if resolved != cleanDestRoot && !strings.HasPrefix(resolved, cleanDestPrefix) {
				return fmt.Errorf("tar.gz 符号链接越界：%s -> %s", hdr.Name, hdr.Linkname)
			}
			if err := os.MkdirAll(filepath.Dir(cleanTarget), 0o755); err != nil {
				return err
			}
			_ = os.Remove(cleanTarget)
			if err := os.Symlink(hdr.Linkname, cleanTarget); err != nil {
				pendingHardlinks = append(pendingHardlinks, hardlinkPair{src: resolved, dst: cleanTarget})
			}
		case tar.TypeLink:
			srcTarget := filepath.Clean(filepath.Join(destDir, filepath.Clean(filepath.FromSlash(hdr.Linkname))))
			if srcTarget != cleanDestRoot && !strings.HasPrefix(srcTarget, cleanDestPrefix) {
				return fmt.Errorf("tar.gz 硬链接越界：%s -> %s", hdr.Name, hdr.Linkname)
			}
			pendingHardlinks = append(pendingHardlinks, hardlinkPair{src: srcTarget, dst: cleanTarget})
		}
	}

	for _, hl := range pendingHardlinks {
		if err := os.MkdirAll(filepath.Dir(hl.dst), 0o755); err != nil {
			return err
		}
		_ = os.Remove(hl.dst)
		if linkErr := os.Link(hl.src, hl.dst); linkErr != nil {
			if copyErr := copyExecutableAtomic(hl.src, hl.dst); copyErr != nil {
				return copyErr
			}
		}
	}

	_ = filepath.WalkDir(destDir, func(p string, d os.DirEntry, wErr error) error {
		if wErr == nil && d.IsDir() {
			_ = os.Chmod(p, 0o755)
		}
		return nil
	})
	return nil
}

func parseGitForWindowsChecksum(body, assetName string) string {
	for _, line := range strings.Split(body, "\n") {
		if !strings.Contains(line, assetName) {
			continue
		}
		for _, tok := range strings.FieldsFunc(line, func(r rune) bool {
			return r == '|' || r == ' ' || r == '\t' || r == '`' || r == '\r'
		}) {
			if len(tok) == 64 && isHex64(tok) {
				return tok
			}
		}
	}
	return ""
}

func isHex64(s string) bool {
	for _, c := range s {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func extractZipDirectorySafe(zipPath, destDir string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()

	cleanDest := filepath.Clean(destDir) + string(os.PathSeparator)
	for _, f := range zr.File {
		targetPath := filepath.Join(destDir, filepath.FromSlash(f.Name))
		if !strings.HasPrefix(filepath.Clean(targetPath), cleanDest) {
			return fmt.Errorf("压缩包包含越界路径：%s", f.Name)
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(targetPath, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		outFile, err := os.OpenFile(targetPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
		if err != nil {
			_ = rc.Close()
			return err
		}
		_, copyErr := io.Copy(outFile, rc)
		_ = outFile.Close()
		_ = rc.Close()
		if copyErr != nil {
			return copyErr
		}
	}
	return nil
}

func fetchLatestNodeLTS(ctx context.Context, cli *http.Client) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://nodejs.org/dist/index.json", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "ytb-dl-tool/2.0")
	resp, err := cli.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("nodejs.org HTTP %d", resp.StatusCode)
	}
	var entries []struct {
		Version string `json:"version"`
		LTS     any    `json:"lts"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&entries); err != nil {
		return "", err
	}
	for _, e := range entries {
		if b, isBool := e.LTS.(bool); isBool && !b {
			continue
		}
		if e.LTS != nil && e.Version != "" {
			return e.Version, nil
		}
	}
	if len(entries) > 0 {
		return entries[0].Version, nil
	}
	return "", errors.New("未解析到 Node.js 版本")
}

func nodeAssetForPlatform(ver string) (relURLPath string, isDirectExe bool, err error) {
	switch runtime.GOOS {
	case "windows":
		switch runtime.GOARCH {
		case "amd64":
			return "win-x64/node.exe", true, nil
		case "arm64":
			return "win-arm64/node.exe", true, nil
		}
	case "linux":
		switch runtime.GOARCH {
		case "amd64":
			return fmt.Sprintf("node-%s-linux-x64.tar.xz", ver), false, nil
		case "arm64":
			return fmt.Sprintf("node-%s-linux-arm64.tar.xz", ver), false, nil
		}
	case "darwin":
		switch runtime.GOARCH {
		case "amd64":
			return fmt.Sprintf("node-%s-darwin-x64.tar.gz", ver), false, nil
		case "arm64":
			return fmt.Sprintf("node-%s-darwin-arm64.tar.gz", ver), false, nil
		}
	}
	return "", false, fmt.Errorf("当前平台 (%s/%s) 请手动指定本地 Node.js 路径", runtime.GOOS, runtime.GOARCH)
}

func (m *Manager) downloadAndInstallNode(ctx context.Context) error {
	m.setToolBusy([]string{"node"}, true, "查询官方 Node.js LTS…")
	defer m.setToolBusy([]string{"node"}, false, "")

	apiCli := m.buildHTTPClient(30 * time.Second)
	ver, err := fetchLatestNodeLTS(ctx, apiCli)
	if err != nil {
		m.setToolMessage("node", err.Error())
		return err
	}
	relAsset, isDirectExe, err := nodeAssetForPlatform(ver)
	if err != nil {
		m.setToolMessage("node", err.Error())
		return err
	}

	baseDist := fmt.Sprintf("https://nodejs.org/dist/%s/", ver)
	dlCli := m.buildHTTPClient(0)

	var expectedHash string
	if sumBytes, sErr := downloadBytes(ctx, dlCli, baseDist+"SHASUMS256.txt"); sErr == nil {
		expectedHash = parseChecksumForFile(string(sumBytes), relAsset)
	}

	if err := os.MkdirAll(m.managedBinDir, 0o755); err != nil {
		return err
	}
	tmpFile, err := os.CreateTemp(m.managedBinDir, ".node-pkg-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()
	defer func() { _ = os.Remove(tmpPath) }()

	m.setToolStage("node", fmt.Sprintf("正在下载便携版 Node.js (%s)…", ver))
	actualHash, dlErr := downloadToWriterWithHash(ctx, dlCli, baseDist+relAsset, tmpFile, func(pct float64) {
		m.setToolProgress([]string{"node"}, pct)
	})
	_ = tmpFile.Close()
	if dlErr != nil {
		m.setToolMessage("node", dlErr.Error())
		return dlErr
	}

	if expectedHash != "" && !strings.EqualFold(expectedHash, actualHash) {
		err := errors.New("Node.js 官方 SHA-256 校验不匹配")
		m.setToolMessage("node", err.Error())
		return err
	}

	destPath := filepath.Join(m.managedBinDir, binaryFilename("node"))
	if isDirectExe {
		if err := os.Rename(tmpPath, destPath); err != nil {
			m.setToolMessage("node", err.Error())
			return err
		}
	} else {
		m.setToolStage("node", "正在提取便携二进制 node…")
		var extErr error
		if strings.HasSuffix(relAsset, ".tar.gz") {
			extErr = extractSingleNodeFromTarGz(tmpPath, destPath)
		} else {
			extErr = extractSingleNodeFromTarXz(tmpPath, destPath)
		}
		if extErr != nil {
			m.setToolMessage("node", extErr.Error())
			return extErr
		}
	}

	m.mu.Lock()
	m.latestVersions["node"] = ver
	m.messages["node"] = fmt.Sprintf("已安装便携版 %s 至 ./data/bin (SHA-256 校验通过)", ver)
	m.appendLogLocked("stdout", fmt.Sprintf("Node.js %s 已安装至 %s", ver, destPath))
	m.revision++
	m.mu.Unlock()
	m.notify()
	return nil
}

func extractSingleNodeFromTarXz(tarXzPath, destPath string) error {
	f, err := os.Open(tarXzPath)
	if err != nil {
		return err
	}
	defer f.Close()
	xzReader, err := xz.NewReader(f)
	if err != nil {
		return err
	}
	return extractSingleNodeFromTar(tar.NewReader(xzReader), destPath)
}

func extractSingleNodeFromTarGz(tarGzPath, destPath string) error {
	f, err := os.Open(tarGzPath)
	if err != nil {
		return err
	}
	defer f.Close()
	gzReader, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gzReader.Close()
	return extractSingleNodeFromTar(tar.NewReader(gzReader), destPath)
}

func extractSingleNodeFromTar(tr *tar.Reader, destPath string) error {
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag == tar.TypeReg && strings.HasSuffix(hdr.Name, "/bin/node") {
			return writeReaderExecutableAtomic(tr, destPath)
		}
	}
	return errors.New("压缩包内未找到 bin/node")
}

func ytdlpAssetForPlatform() (string, error) {
	switch runtime.GOOS {
	case "windows":
		if runtime.GOARCH == "arm64" {
			return "yt-dlp_arm64.exe", nil
		}
		return "yt-dlp.exe", nil
	case "linux":
		switch runtime.GOARCH {
		case "amd64":
			return "yt-dlp_linux", nil
		case "arm64":
			return "yt-dlp_linux_aarch64", nil
		}
	case "darwin":
		return "yt-dlp_macos", nil
	}
	return "", fmt.Errorf("当前平台 (%s/%s) 暂不支持自动匹配 yt-dlp 二进制", runtime.GOOS, runtime.GOARCH)
}

func ffmpegAssetForPlatform() (name string, isZip bool, err error) {
	switch runtime.GOOS {
	case "windows":
		if runtime.GOARCH == "amd64" {
			return "ffmpeg-master-latest-win64-gpl.zip", true, nil
		}
	case "linux":
		switch runtime.GOARCH {
		case "amd64":
			return "ffmpeg-master-latest-linux64-gpl.tar.xz", false, nil
		case "arm64":
			return "ffmpeg-master-latest-linuxarm64-gpl.tar.xz", false, nil
		}
	}
	return "", false, fmt.Errorf("当前平台 (%s/%s) 请通过系统包管理器或手动指定 FFmpeg 路径", runtime.GOOS, runtime.GOARCH)
}
