//go:build !server

package main

import (
	"context"
	"log"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	"github.com/wailsapp/wails/v2/pkg/runtime"

	"ytb-dl-tool/frontend"
	"ytb-dl-tool/internal/config"
	"ytb-dl-tool/internal/logger"
	"ytb-dl-tool/internal/service"
	"ytb-dl-tool/internal/version"
)

func main() {
	paths, err := config.GetPortableDataDir()
	if err != nil {
		log.Fatalf("resolve portable data dir: %v", err)
	}

	cfgMgr, err := config.NewManager(paths.ConfigFile)
	if err != nil {
		log.Fatalf("load base.toml: %v", err)
	}
	rawCfg := cfgMgr.GetRawConfig()

	logMgr, err := logger.NewManager(paths.LogsDir, rawCfg.LogLevel, rawCfg.LogRetentionDays)
	if err != nil {
		log.Fatalf("init logger: %v", err)
	}

	distFS, err := frontend.DistFS()
	if err != nil {
		log.Fatalf("load embedded frontend: %v", err)
	}

	appSvc := service.NewAppService("desktop", paths, cfgMgr, logMgr)

	err = wails.Run(&options.App{
		Title:     "YTB Studio Deck " + version.Version + " · Media Recorder & Archiver",
		Width:     1360,
		Height:    860,
		MinWidth:  1040,
		MinHeight: 680,
		AssetServer: &assetserver.Options{
			Assets: distFS,
		},
		BackgroundColour: &options.RGBA{R: 238, G: 237, B: 232, A: 255},
		OnStartup: func(ctx context.Context) {
			appSvc.SetContext(ctx)
			appSvc.SetEventEmitter(func(eventName string, data any) {
				runtime.EventsEmit(ctx, eventName, data)
			})
			appSvc.SetPathPicker(func(kind string, currentPath string) (string, error) {
				defaultDir := resolveDialogStartDir(currentPath)
				if kind == "directory" {
					return runtime.OpenDirectoryDialog(ctx, runtime.OpenDialogOptions{
						DefaultDirectory: defaultDir,
						Title:            "Select Directory",
					})
				}
				return runtime.OpenFileDialog(ctx, runtime.OpenDialogOptions{
					DefaultDirectory: defaultDir,
					Title:            "Select File",
				})
			})
		},
		OnShutdown: func(_ context.Context) {
			appSvc.Shutdown()
		},
		Bind: []interface{}{
			appSvc,
		},
		Windows: &windows.Options{
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
			WebviewUserDataPath:  paths.WebViewDir,
		},
	})
	if err != nil {
		log.Fatalf("wails run error: %v", err)
	}
}

func resolveDialogStartDir(current string) string {
	if current == "" {
		return ""
	}
	st, err := os.Stat(current)
	if err == nil {
		if st.IsDir() {
			return current
		}
		return filepath.Dir(current)
	}
	parent := filepath.Dir(current)
	if pst, pErr := os.Stat(parent); pErr == nil && pst.IsDir() {
		return parent
	}
	return ""
}
