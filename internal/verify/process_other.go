//go:build !darwin && !linux

package verify

import "os/exec"

func prepareCommand(cmd *exec.Cmd) {}
