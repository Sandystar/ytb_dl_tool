//go:build !windows

package procutil

import "os/exec"

func HideWindow(_ *exec.Cmd) {}
