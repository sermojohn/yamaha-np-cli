//go:build !unix

package relay

import "os/exec"

func ownGroup(*exec.Cmd) {}

func killTree(cmd *exec.Cmd) { cmd.Process.Kill() }
