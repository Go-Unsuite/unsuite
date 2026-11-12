package safetyexternal

import "os"

func Touch()       {}
func Environment() { _ = os.Setenv("EXTERNAL_TTL", "1") }
func Directory()   { _ = os.Chdir(".") }
