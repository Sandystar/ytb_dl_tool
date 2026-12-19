package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// PortablePaths holds all resolved directories inside the portable ./data folder.
type PortablePaths struct {
	AppRootDir      string `json:"appRootDir"`
	DataDir         string `json:"dataDir"`
	ConfigsDir      string `json:"configsDir"`
	ConfigFile      string `json:"configFile"`
	TaskHistoryFile string `json:"taskHistoryFile"`
	LogsDir         string `json:"logsDir"`
	BinDir          string `json:"binDir"`
	WebViewDir      string `json:"webViewDir"`
}

var (
	pathsOnce     sync.Once
	resolvedPaths PortablePaths
	pathsErr      error
)

// GetPortableDataDir resolves the portable ./data directory strictly next to the executable,
// never writing to system AppData / ~/.cache. In dev/test temporary directories, it falls back
// to ./data inside the current working repository root.
func GetPortableDataDir() (PortablePaths, error) {
	pathsOnce.Do(func() {
		resolvedPaths, pathsErr = computePortablePaths()
	})
	return resolvedPaths, pathsErr
}

// ResolvePortablePathsAt builds PortablePaths rooted at a custom data directory (useful for tests/overrides).
func ResolvePortablePathsAt(dataDir string) (PortablePaths, error) {
	absData, err := filepath.Abs(dataDir)
	if err != nil {
		return PortablePaths{}, err
	}
	p := PortablePaths{
		AppRootDir:      filepath.Dir(absData),
		DataDir:         absData,
		ConfigsDir:      filepath.Join(absData, "configs"),
		ConfigFile:      filepath.Join(absData, "configs", "base.toml"),
		TaskHistoryFile: filepath.Join(absData, "task_history.json"),
		LogsDir:         filepath.Join(absData, "logs"),
		BinDir:          filepath.Join(absData, "bin"),
		WebViewDir:      filepath.Join(absData, "webview2"),
	}
	for _, dir := range []string{p.DataDir, p.ConfigsDir, p.LogsDir, p.BinDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return PortablePaths{}, err
		}
	}
	if runtime.GOOS == "windows" {
		_ = os.MkdirAll(p.WebViewDir, 0o755)
	}
	return p, nil
}

func computePortablePaths() (PortablePaths, error) {
	if envDir := strings.TrimSpace(os.Getenv("YTB_DL_DATA_DIR")); envDir != "" {
		return ResolvePortablePathsAt(envDir)
	}

	appRoot, err := detectAppRoot()
	if err != nil {
		return PortablePaths{}, err
	}
	return ResolvePortablePathsAt(filepath.Join(appRoot, "data"))
}

func detectAppRoot() (string, error) {
	exePath, err := os.Executable()
	if err != nil {
		return os.Getwd()
	}
	realExe, err := filepath.EvalSymlinks(exePath)
	if err == nil {
		exePath = realExe
	}
	exeDir := filepath.Dir(exePath)

	// macOS .app bundle: <Parent>/MyApp.app/Contents/MacOS/MyApp -> <Parent>
	if runtime.GOOS == "darwin" {
		normalized := filepath.ToSlash(exeDir)
		if idx := strings.Index(normalized, ".app/Contents/MacOS"); idx > 0 {
			bundlePath := normalized[:idx+4]
			exeDir = filepath.Dir(filepath.FromSlash(bundlePath))
		}
	}

	// Detect dev / go run / wails dev / go test temporary build locations
	slashExe := strings.ToLower(filepath.ToSlash(exePath))
	isTempOrDev := strings.Contains(slashExe, "/go-build") ||
		strings.Contains(slashExe, "/build/bin") ||
		strings.Contains(slashExe, "/appdata/local/temp/") ||
		strings.HasSuffix(slashExe, ".test") ||
		strings.HasSuffix(slashExe, ".test.exe")

	if isTempOrDev {
		if wd, wdErr := os.Getwd(); wdErr == nil {
			if root := findRepoRoot(wd); root != "" {
				return root, nil
			}
			return wd, nil
		}
	}

	return exeDir, nil
}

func findRepoRoot(start string) string {
	cur := start
	for i := 0; i < 6; i++ {
		if _, err := os.Stat(filepath.Join(cur, "data.sample")); err == nil {
			return cur
		}
		if _, err := os.Stat(filepath.Join(cur, "src", "go.mod")); err == nil {
			return cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return ""
}
