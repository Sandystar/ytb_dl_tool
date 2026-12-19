package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/BurntSushi/toml"
)

const SecretMask = "********"

var fnosVolPrefixRe = regexp.MustCompile(`^/vol\d+/\d+(/.*)$`)

type ProxyConfig struct {
	Enabled bool   `json:"enabled" toml:"enabled"`
	URL     string `json:"url" toml:"url"`
}

type DownloadBehaviorConfig struct {
	OutputDir       string `json:"output_dir" toml:"output_dir"`
	ArchiveFilename string `json:"archive_filename" toml:"archive_filename"`
	OutputTemplate  string `json:"output_template" toml:"output_template"`
}

type WebDAVConfig struct {
	Enabled          bool   `json:"enabled" toml:"enabled"`
	URL              string `json:"url" toml:"url"`
	Username         string `json:"username" toml:"username"`
	Password         string `json:"password" toml:"password"`
	PasswordSet      bool   `json:"password_set,omitempty" toml:"-"`
	RemotePath       string `json:"remote_path" toml:"remote_path"`
	FullSHA256Verify bool   `json:"full_sha256_verify" toml:"full_sha256_verify"`
}

type GitSyncConfig struct {
	Enabled        bool   `json:"enabled" toml:"enabled"`
	RemoteName     string `json:"remote_name" toml:"remote_name"`
	RemoteURL      string `json:"remote_url" toml:"remote_url"`
	Branch         string `json:"branch" toml:"branch"`
	AuthMode       string `json:"auth_mode" toml:"auth_mode"` // "token" | "basic" | "ssh" | "none"
	Token          string `json:"token" toml:"token"`
	TokenSet       bool   `json:"token_set,omitempty" toml:"-"`
	Username       string `json:"username" toml:"username"`
	Password       string `json:"password" toml:"password"`
	PasswordSet    bool   `json:"password_set,omitempty" toml:"-"`
	SSHKeyPath     string `json:"ssh_key_path" toml:"ssh_key_path"`
	AuthorName     string `json:"author_name" toml:"author_name"`
	AuthorEmail    string `json:"author_email" toml:"author_email"`
	CommitTemplate string `json:"commit_template" toml:"commit_template"`
	MaxFileSizeMB  int    `json:"max_file_size_mb" toml:"max_file_size_mb"`
}

type ToolchainConfig struct {
	YtDlpPath    string `json:"ytdlp_path" toml:"ytdlp_path"`
	FFmpegPath   string `json:"ffmpeg_path" toml:"ffmpeg_path"`
	FFprobePath  string `json:"ffprobe_path" toml:"ffprobe_path"`
	NodePath     string `json:"node_path" toml:"node_path"`
	GitPath      string `json:"git_path" toml:"git_path"`
	GitHubMirror string `json:"github_mirror" toml:"github_mirror"`
}

type PipelineStepsConfig struct {
	UpdateYtDlp   bool `json:"update_ytdlp" toml:"update_ytdlp"`
	Download      bool `json:"download" toml:"download"`
	CleanNoise    bool `json:"clean_noise" toml:"clean_noise"`
	ArchiveWebDAV bool `json:"archive_webdav" toml:"archive_webdav"`
	GitSync       bool `json:"git_sync" toml:"git_sync"`
}

type ScheduleConfig struct {
	Enabled   bool                `json:"enabled" toml:"enabled"`
	Mode      string              `json:"mode" toml:"mode"` // "daily" | "weekly" | "cron"
	DailyTime string              `json:"daily_time" toml:"daily_time"`
	WeekDays  []int               `json:"week_days" toml:"week_days"`
	CronExpr  string              `json:"cron_expr" toml:"cron_expr"`
	Steps     PipelineStepsConfig `json:"steps" toml:"steps"`
}

type BaseConfig struct {
	Language         string                 `json:"language" toml:"language"`
	Theme            string                 `json:"theme" toml:"theme"`
	LogLevel         string                 `json:"log_level" toml:"log_level"`
	LogRetentionDays int                    `json:"log_retention_days" toml:"log_retention_days"`
	TaskHistoryLimit int                    `json:"task_history_limit" toml:"task_history_limit"`
	ServerPort       int                    `json:"server_port" toml:"server_port"`
	WorkDir          string                 `json:"work_dir" toml:"work_dir"`
	CookieFile       string                 `json:"cookie_file" toml:"cookie_file"`
	Proxy            ProxyConfig            `json:"proxy" toml:"proxy"`
	Download         DownloadBehaviorConfig `json:"download" toml:"download"`
	WebDAV           WebDAVConfig           `json:"webdav" toml:"webdav"`
	Git              GitSyncConfig          `json:"git" toml:"git"`
	Toolchain        ToolchainConfig        `json:"toolchain" toml:"toolchain"`
	Schedule         ScheduleConfig         `json:"schedule" toml:"schedule"`
}

func DefaultBaseConfig() BaseConfig {
	return BaseConfig{
		Language:         "zh-CN",
		Theme:            "light",
		LogLevel:         "info",
		LogRetentionDays: 7,
		TaskHistoryLimit: 200,
		ServerPort:       8080,
		WorkDir:          "",
		CookieFile:       "cookies.txt",
		Proxy: ProxyConfig{
			Enabled: false,
			URL:     "",
		},
		Download: DownloadBehaviorConfig{
			OutputDir:       "video",
			ArchiveFilename: "archive.txt",
			OutputTemplate:  "%(upload_date>%Y)s/%(upload_date)s/%(id)s.%(ext)s",
		},
		WebDAV: WebDAVConfig{
			Enabled:          false,
			URL:              "",
			Username:         "",
			Password:         "",
			RemotePath:       "/",
			FullSHA256Verify: false,
		},
		Git: GitSyncConfig{
			Enabled:        false,
			RemoteName:     "origin",
			RemoteURL:      "",
			Branch:         "main",
			AuthMode:       "token",
			CommitTemplate: "更新 {{date}}",
			MaxFileSizeMB:  50,
		},
		Toolchain: ToolchainConfig{},
		Schedule: ScheduleConfig{
			Enabled:   false,
			Mode:      "daily",
			DailyTime: "03:00",
			WeekDays:  []int{0},
			CronExpr:  "0 3 * * *",
			Steps: PipelineStepsConfig{
				UpdateYtDlp:   false,
				Download:      true,
				CleanNoise:    true,
				ArchiveWebDAV: true,
				GitSync:       true,
			},
		},
	}
}

// NormalizeFNOSWebDAVPath strips internal FNOS volume prefixes like /vol3/1001/Share/... -> /Share/...
func NormalizeFNOSWebDAVPath(p string) (normalized string, stripped bool) {
	trimmed := strings.TrimSpace(strings.ReplaceAll(p, "\\", "/"))
	if trimmed == "" {
		return "/", false
	}
	if !strings.HasPrefix(trimmed, "/") {
		trimmed = "/" + trimmed
	}
	if m := fnosVolPrefixRe.FindStringSubmatch(trimmed); len(m) == 2 {
		return m[1], true
	}
	return trimmed, false
}

type Manager struct {
	mu         sync.RWMutex
	configPath string
	current    BaseConfig
}

func NewManager(configPath string) (*Manager, error) {
	m := &Manager{configPath: configPath}
	if err := m.loadOrInit(); err != nil {
		return nil, err
	}
	return m, nil
}

func (m *Manager) loadOrInit() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	cfgDir := filepath.Dir(m.configPath)
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		return err
	}

	raw, err := os.ReadFile(m.configPath)
	if errors.Is(err, os.ErrNotExist) {
		// Seamless one-time migration from legacy base.json if present
		legacyJSONPath := filepath.Join(cfgDir, "base.json")
		if legacyBytes, lErr := os.ReadFile(legacyJSONPath); lErr == nil {
			cfg := DefaultBaseConfig()
			if jErr := json.Unmarshal(legacyBytes, &cfg); jErr == nil {
				normalizeConfig(&cfg)
				m.current = cfg
				if wErr := writeConfigAtomic(m.configPath, cfg); wErr != nil {
					return wErr
				}
				_ = os.Remove(legacyJSONPath)
				return nil
			}
		}

		cfg := DefaultBaseConfig()
		m.current = cfg
		return writeConfigAtomic(m.configPath, cfg)
	}
	if err != nil {
		return fmt.Errorf("read base.toml: %w", err)
	}

	cfg := DefaultBaseConfig()
	content := string(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf")))
	if strings.HasPrefix(strings.TrimSpace(content), "{") {
		if err := json.Unmarshal([]byte(content), &cfg); err != nil {
			return fmt.Errorf("parse legacy json config: %w", err)
		}
	} else {
		if _, err := toml.Decode(content, &cfg); err != nil {
			return fmt.Errorf("parse base.toml: %w", err)
		}
	}
	normalizeConfig(&cfg)
	m.current = cfg
	return nil
}

// GetRawConfig returns an unmasked copy for internal backend services (WebDAV/Git/Downloader).
func (m *Manager) GetRawConfig() BaseConfig {
	m.mu.RLock()
	defer m.mu.RUnlock()
	cp := m.current
	cp.Schedule.WeekDays = append([]int(nil), m.current.Schedule.WeekDays...)
	return cp
}

// GetConfig returns a frontend-safe copy where sensitive secrets are masked.
func (m *Manager) GetConfig() BaseConfig {
	cfg := m.GetRawConfig()
	return maskSecrets(cfg)
}

// UpdateConfig validates, preserves masked secrets if unchanged, and atomically persists to base.toml.
func (m *Manager) UpdateConfig(next BaseConfig) (BaseConfig, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if next.WebDAV.Password == SecretMask {
		next.WebDAV.Password = m.current.WebDAV.Password
	}
	if next.Git.Token == SecretMask {
		next.Git.Token = m.current.Git.Token
	}
	if next.Git.Password == SecretMask {
		next.Git.Password = m.current.Git.Password
	}
	next.WebDAV.PasswordSet = false
	next.Git.TokenSet = false
	next.Git.PasswordSet = false

	normalizeConfig(&next)
	if err := validateBaseConfig(next); err != nil {
		return BaseConfig{}, err
	}
	if err := writeConfigAtomic(m.configPath, next); err != nil {
		return BaseConfig{}, err
	}
	m.current = next
	return maskSecrets(next), nil
}

func maskSecrets(cfg BaseConfig) BaseConfig {
	if cfg.WebDAV.Password != "" {
		cfg.WebDAV.PasswordSet = true
		cfg.WebDAV.Password = SecretMask
	}
	if cfg.Git.Token != "" {
		cfg.Git.TokenSet = true
		cfg.Git.Token = SecretMask
	}
	if cfg.Git.Password != "" {
		cfg.Git.PasswordSet = true
		cfg.Git.Password = SecretMask
	}
	return cfg
}

// ConfigsDir returns the portable ./data/configs directory where all tool & download configs reside.
func (m *Manager) ConfigsDir() string {
	return filepath.Dir(m.configPath)
}

// ResolveProxyURL returns the normalized active global proxy URL (e.g. "http://127.0.0.1:7890"), or "" if disabled.
func (m *Manager) ResolveProxyURL() string {
	cfg := m.GetRawConfig()
	if !cfg.Proxy.Enabled {
		return ""
	}
	return NormalizeProxyURL(cfg.Proxy.URL)
}

func NormalizeProxyURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if !strings.Contains(trimmed, "://") {
		return "http://" + trimmed
	}
	return trimmed
}

func (m *Manager) ResolveWorkDir() string {
	cfg := m.GetRawConfig()
	w := strings.TrimSpace(cfg.WorkDir)
	if w == "" {
		return ""
	}
	abs, err := filepath.Abs(w)
	if err != nil {
		return w
	}
	return abs
}

func (m *Manager) ResolveCookieFile() string {
	cfg := m.GetRawConfig()
	c := strings.TrimSpace(cfg.CookieFile)
	if c == "" {
		return ""
	}
	if filepath.IsAbs(c) {
		return filepath.Clean(c)
	}
	cfgDir := m.ConfigsDir()
	candidates := []string{
		filepath.Join(cfgDir, c),
		filepath.Join(filepath.Dir(cfgDir), c),
	}
	if workDir := m.ResolveWorkDir(); workDir != "" {
		candidates = append(candidates, filepath.Join(workDir, c))
	}
	for _, cand := range candidates {
		if st, err := os.Stat(cand); err == nil && !st.IsDir() {
			return filepath.Clean(cand)
		}
	}
	return filepath.Clean(candidates[0])
}

func (m *Manager) ResolveOutputRoot() string {
	cfg := m.GetRawConfig()
	out := strings.TrimSpace(cfg.Download.OutputDir)
	if out == "" {
		out = "video"
	}
	if filepath.IsAbs(out) {
		return filepath.Clean(out)
	}
	workDir := m.ResolveWorkDir()
	if workDir == "" {
		return filepath.Clean(out)
	}
	return filepath.Join(workDir, out)
}

func normalizeConfig(cfg *BaseConfig) {
	switch cfg.Language {
	case "zh-CN", "en-US":
	default:
		cfg.Language = "zh-CN"
	}
	switch cfg.Theme {
	case "light", "dark", "system":
	default:
		cfg.Theme = "light"
	}
	switch strings.ToLower(cfg.LogLevel) {
	case "debug", "info", "warn", "error":
		cfg.LogLevel = strings.ToLower(cfg.LogLevel)
	default:
		cfg.LogLevel = "info"
	}
	if cfg.LogRetentionDays <= 0 {
		cfg.LogRetentionDays = 7
	}
	if cfg.TaskHistoryLimit <= 0 {
		cfg.TaskHistoryLimit = 200
	} else if cfg.TaskHistoryLimit < 10 {
		cfg.TaskHistoryLimit = 10
	} else if cfg.TaskHistoryLimit > 2000 {
		cfg.TaskHistoryLimit = 2000
	}
	if cfg.ServerPort <= 0 || cfg.ServerPort > 65535 {
		cfg.ServerPort = 8080
	}
	cfg.Proxy.URL = NormalizeProxyURL(cfg.Proxy.URL)
	if strings.TrimSpace(cfg.Download.OutputDir) == "" {
		cfg.Download.OutputDir = "video"
	}
	if strings.TrimSpace(cfg.Download.ArchiveFilename) == "" {
		cfg.Download.ArchiveFilename = "archive.txt"
	}
	if strings.TrimSpace(cfg.Download.OutputTemplate) == "" {
		cfg.Download.OutputTemplate = "%(upload_date>%Y)s/%(upload_date)s/%(id)s.%(ext)s"
	}
	cfg.WebDAV.URL = strings.TrimRight(strings.TrimSpace(cfg.WebDAV.URL), "/")
	normPath, _ := NormalizeFNOSWebDAVPath(cfg.WebDAV.RemotePath)
	cfg.WebDAV.RemotePath = normPath

	if strings.TrimSpace(cfg.Git.RemoteName) == "" {
		cfg.Git.RemoteName = "origin"
	}
	cfg.Git.RemoteURL = strings.TrimSpace(cfg.Git.RemoteURL)
	if strings.TrimSpace(cfg.Git.Branch) == "" {
		cfg.Git.Branch = "main"
	}
	switch cfg.Git.AuthMode {
	case "token", "basic", "ssh", "none":
	case "system":
		cfg.Git.AuthMode = "none"
	default:
		cfg.Git.AuthMode = "token"
	}
	if strings.TrimSpace(cfg.Git.CommitTemplate) == "" {
		cfg.Git.CommitTemplate = "更新 {{date}}"
	}
	if cfg.Git.MaxFileSizeMB <= 0 {
		cfg.Git.MaxFileSizeMB = 50
	}
	switch cfg.Schedule.Mode {
	case "daily", "weekly", "cron":
	default:
		cfg.Schedule.Mode = "daily"
	}
	if strings.TrimSpace(cfg.Schedule.DailyTime) == "" {
		cfg.Schedule.DailyTime = "03:00"
	}
	if strings.TrimSpace(cfg.Schedule.CronExpr) == "" {
		cfg.Schedule.CronExpr = "0 3 * * *"
	}
}

func validateBaseConfig(cfg BaseConfig) error {
	baseName := filepath.Base(cfg.Download.ArchiveFilename)
	if baseName != cfg.Download.ArchiveFilename || baseName == "." || baseName == ".." {
		return errors.New("archive_filename must be a single file name")
	}
	if filepath.IsAbs(cfg.Download.OutputTemplate) || strings.Contains(cfg.Download.OutputTemplate, "..") {
		return errors.New("output_template must be a relative path template")
	}
	return nil
}

func writeConfigAtomic(targetPath string, cfg BaseConfig) error {
	clean := cfg
	clean.WebDAV.PasswordSet = false
	clean.Git.TokenSet = false
	clean.Git.PasswordSet = false

	var buf bytes.Buffer
	buf.WriteString("# YTB Studio Deck — Base Environment & Credentials Configuration (TOML)\n\n")
	if err := toml.NewEncoder(&buf).Encode(clean); err != nil {
		return err
	}

	dir := filepath.Dir(targetPath)
	tmpFile, err := os.CreateTemp(dir, ".base-*.toml.tmp")
	if err != nil {
		return err
	}
	tmpName := tmpFile.Name()
	defer func() { _ = os.Remove(tmpName) }()

	if _, err := tmpFile.Write(buf.Bytes()); err != nil {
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
	return os.Rename(tmpName, targetPath)
}
