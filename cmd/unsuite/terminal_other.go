//go:build !darwin && !linux

package main

import "os"

func stdoutTerminal() bool {
	info, err := os.Stdout.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}
