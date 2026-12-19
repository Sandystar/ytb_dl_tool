package downloader

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"ytb-dl-tool/internal/config"
	"ytb-dl-tool/internal/domain"
	"ytb-dl-tool/internal/workspace"
)

const ProgressPrefix = "__YTB_DL_TOOL_PROGRESS__"

const YtDlpProgressTemplate = `download:` + ProgressPrefix + `{"media_id":%(info.id)j,"title":%(info.title)j,"filename":%(progress.filename)j,"percent":%(progress._percent_str)j,"downloaded_bytes":%(progress._downloaded_bytes_str)j,"total_bytes":%(progress._total_bytes_str)j,"speed":%(progress._speed_str)j,"eta":%(progress._eta_str)j}`

type PlannedTask struct {
	ID              string
	Index           int
	Name            string
	URL             string
	OutputDirectory string // posix relative
	OutputTemplate  string
	ArchivePath     string
	Profile         string
	Incremental     bool
	MatchFilter     string
	UpdateKey       string
	Argv            []string
	CommandPreview  string
	WorkingDir      string
}

type PlanOptions struct {
	ConfigsDir       string
	WorkDir          string
	OutputRoot       string
	CookieFile       string
	ProxyURL         string
	YtDlpExecutable  string
	FFmpegPath       string
	NodePath         string
	Behavior         config.DownloadBehaviorConfig
	Sources          []domain.SourceGroupDTO
	ResolvedPolicies map[string]workspace.ResolvedPolicy
}

func BuildTasks(opts PlanOptions) ([]PlannedTask, error) {
	if strings.TrimSpace(opts.WorkDir) == "" {
		return nil, fmt.Errorf("工作目录未配置")
	}
	absOutRoot, err := filepath.Abs(opts.OutputRoot)
	if err != nil {
		return nil, err
	}
	ytdlpConf := filepath.Join(opts.ConfigsDir, "yt-dlp.conf")

	var tasks []PlannedTask
	idx := 0
	for _, group := range opts.Sources {
		for _, target := range group.Targets {
			idx++
			relDir := filepath.FromSlash(strings.Trim(target.OutputDirectory, "/"))
			targetOutDir := filepath.Clean(filepath.Join(absOutRoot, relDir))
			if !strings.HasPrefix(strings.ToLower(targetOutDir), strings.ToLower(absOutRoot)) {
				return nil, fmt.Errorf("来源 %q 输出目录越界：%s", group.Name, target.OutputDirectory)
			}

			outputTemplate := filepath.Join(targetOutDir, filepath.FromSlash(opts.Behavior.OutputTemplate))
			archivePath := filepath.Join(targetOutDir, opts.Behavior.ArchiveFilename)

			var matchFilter string
			if target.Profile != "" {
				if pol, ok := opts.ResolvedPolicies[target.Profile]; ok {
					matchFilter = workspace.CompileMatchFilter(pol)
				}
			}

			argv := buildTaskArgv(opts, ytdlpConf, outputTemplate, archivePath, matchFilter, target.Incremental, target.URL)

			taskID := fmt.Sprintf("source-%03d", idx)
			tasks = append(tasks, PlannedTask{
				ID:              taskID,
				Index:           idx,
				Name:            group.Name,
				URL:             target.URL,
				OutputDirectory: strings.Trim(filepath.ToSlash(target.OutputDirectory), "/"),
				OutputTemplate:  outputTemplate,
				ArchivePath:     archivePath,
				Profile:         target.Profile,
				Incremental:     target.Incremental,
				MatchFilter:     matchFilter,
				UpdateKey:       workspace.SourceUpdateKey(group.Name, target.URL, target.OutputDirectory, target.Profile),
				Argv:            argv,
				CommandPreview:  renderCommand(argv),
				WorkingDir:      opts.ConfigsDir,
			})
		}
	}
	return tasks, nil
}

// BuildCustomTask plans an ad-hoc single download task without modifying sources.toml.
func BuildCustomTask(opts PlanOptions, req domain.CustomDownloadRequest) (PlannedTask, error) {
	if strings.TrimSpace(opts.WorkDir) == "" {
		return PlannedTask{}, fmt.Errorf("工作目录未配置")
	}
	targetURL := strings.TrimSpace(req.URL)
	if targetURL == "" {
		return PlannedTask{}, fmt.Errorf("下载链接不能为空")
	}
	absOutRoot, err := filepath.Abs(opts.OutputRoot)
	if err != nil {
		return PlannedTask{}, err
	}

	outDir := strings.Trim(filepath.ToSlash(strings.TrimSpace(req.OutputDirectory)), "/")
	if outDir == "" {
		outDir = "custom"
	}
	relDir := filepath.FromSlash(outDir)
	targetOutDir := filepath.Clean(filepath.Join(absOutRoot, relDir))
	if !strings.HasPrefix(strings.ToLower(targetOutDir), strings.ToLower(absOutRoot)) {
		return PlannedTask{}, fmt.Errorf("输出目录越界：%s", req.OutputDirectory)
	}

	outputTemplate := filepath.Join(targetOutDir, filepath.FromSlash(opts.Behavior.OutputTemplate))
	archivePath := filepath.Join(targetOutDir, opts.Behavior.ArchiveFilename)

	var matchFilter string
	profile := strings.TrimSpace(req.Profile)
	if profile != "" {
		if pol, ok := opts.ResolvedPolicies[profile]; ok {
			matchFilter = workspace.CompileMatchFilter(pol)
		}
	}

	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = "自定义下载"
	}

	ytdlpConf := filepath.Join(opts.ConfigsDir, "yt-dlp.conf")
	argv := buildTaskArgv(opts, ytdlpConf, outputTemplate, archivePath, matchFilter, req.Incremental, targetURL)

	return PlannedTask{
		ID:              fmt.Sprintf("custom-%d", time.Now().UnixMilli()),
		Index:           1,
		Name:            name,
		URL:             targetURL,
		OutputDirectory: outDir,
		OutputTemplate:  outputTemplate,
		ArchivePath:     archivePath,
		Profile:         profile,
		Incremental:     req.Incremental,
		MatchFilter:     matchFilter,
		Argv:            argv,
		CommandPreview:  renderCommand(argv),
		WorkingDir:      opts.ConfigsDir,
	}, nil
}

func buildTaskArgv(opts PlanOptions, ytdlpConf, outputTemplate, archivePath, matchFilter string, incremental bool, targetURL string) []string {
	argv := []string{
		opts.YtDlpExecutable,
		"--ignore-config",
		"--config-locations", ytdlpConf,
		"--encoding", "utf-8",
		"--no-abort-on-error",
		"--newline",
		"--progress-template", YtDlpProgressTemplate,
	}
	if opts.ProxyURL != "" {
		argv = append(argv, "--proxy", opts.ProxyURL)
	}
	if opts.CookieFile != "" {
		argv = append(argv, "--cookies", opts.CookieFile)
	}
	if opts.FFmpegPath != "" {
		argv = append(argv, "--ffmpeg-location", opts.FFmpegPath)
	}
	if opts.NodePath != "" {
		argv = append(argv, "--no-js-runtimes", "--js-runtimes", "node:"+opts.NodePath)
	}
	argv = append(argv,
		"-o", outputTemplate,
		"--download-archive", archivePath,
	)
	if matchFilter != "" {
		argv = append(argv, "--match-filter", matchFilter)
	}
	if incremental {
		argv = append(argv, "--lazy-playlist", "--break-on-existing", "--break-per-input")
	} else {
		argv = append(argv, "--no-break-on-existing")
	}
	argv = append(argv, "--", targetURL)
	return argv
}

func renderCommand(argv []string) string {
	if runtime.GOOS == "windows" {
		parts := make([]string, 0, len(argv))
		for _, a := range argv {
			escaped := strings.ReplaceAll(a, "'", "''")
			parts = append(parts, "'"+escaped+"'")
		}
		return "& " + strings.Join(parts, " ")
	}
	parts := make([]string, 0, len(argv))
	for _, a := range argv {
		if strings.ContainsAny(a, " \t\n\"'\\$&;|<>()*?[]") {
			parts = append(parts, "'"+strings.ReplaceAll(a, "'", `'\''`)+"'")
		} else {
			parts = append(parts, a)
		}
	}
	return strings.Join(parts, " ")
}
