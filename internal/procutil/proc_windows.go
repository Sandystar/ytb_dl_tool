//go:build windows

package procutil

import (
	"os/exec"
	"syscall"
)

// HideWindow prevents console child processes (yt-dlp, ffprobe, git) from flashing CMD windows on Windows desktop.
func HideWindow(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.HideWindow = true
}
