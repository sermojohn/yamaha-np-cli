//go:build unix

package relay

import (
	"os/exec"
	"syscall"
)

// ownGroup starts cmd in its own process group, so killTree reaches the
// processes it starts itself (yt-dlp runs ffmpeg for live streams).
func ownGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// killTree kills cmd's process group.
func killTree(cmd *exec.Cmd) {
	syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
}
