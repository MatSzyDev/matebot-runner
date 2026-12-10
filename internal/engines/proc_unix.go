//go:build !windows

package engines

import "os/exec"

func hideWindow(cmd *exec.Cmd) {}
