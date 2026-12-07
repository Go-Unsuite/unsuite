// Package verify checks rewritten packages with go vet and go test before
// any file is written.
package verify

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strconv"
)

// Failure is a package whose rewritten files did not pass verification.
type Failure struct {
	// Package is the slash-separated directory relative to the root.
	Package string `json:"package"`
	// Step is "vet" or "test".
	Step   string `json:"step"`
	Output string `json:"output"`
	// AlreadyFailing is true when the original package fails the same step,
	// so the failure is not caused by the migration.
	AlreadyFailing bool `json:"already_failing"`
}

// Packages checks each package containing a changed file with go vet and
// go test -race -shuffle=on -count=count. Changed files are supplied through
// -overlay, so the working tree is never modified. Files maps slash-separated
// paths relative to root to their new contents; nil deletes the file.
func Packages(ctx context.Context, root string, files map[string][]byte, count int) ([]Failure, error) {
	if len(files) == 0 {
		return []Failure{}, nil
	}
	tmp, err := os.MkdirTemp("", "unsuite-verify")
	if err != nil {
		return nil, fmt.Errorf("verify: %w", err)
	}
	defer os.RemoveAll(tmp)
	replace := map[string]string{}
	dirs := map[string]bool{}
	i := 0
	for name, data := range files {
		dirs[path.Dir(name)] = true
		if data == nil {
			// An empty replacement deletes the file from the build.
			replace[filepath.Join(root, filepath.FromSlash(name))] = ""
			continue
		}
		i++
		copied := filepath.Join(tmp, strconv.Itoa(i)+".go")
		if err := os.WriteFile(copied, data, 0o600); err != nil {
			return nil, fmt.Errorf("verify: %w", err)
		}
		replace[filepath.Join(root, filepath.FromSlash(name))] = copied
	}
	overlay, err := json.Marshal(map[string]any{"Replace": replace})
	if err != nil {
		return nil, fmt.Errorf("verify: %w", err)
	}
	overlayFile := filepath.Join(tmp, "overlay.json")
	if err := os.WriteFile(overlayFile, overlay, 0o600); err != nil {
		return nil, fmt.Errorf("verify: %w", err)
	}
	packages := make([]string, 0, len(dirs))
	for dir := range dirs {
		packages = append(packages, dir)
	}
	sort.Strings(packages)
	failures := []Failure{}
	for _, pkg := range packages {
		pattern := "./" + pkg
		for _, step := range []struct {
			name string
			args []string
		}{
			{"vet", []string{"vet", pattern}},
			{"test", []string{"test", "-race", "-shuffle=on", "-count=" + strconv.Itoa(count), pattern}},
		} {
			out, err := run(ctx, root, append([]string{step.args[0], "-overlay=" + overlayFile}, step.args[1:]...))
			if ctx.Err() != nil {
				return nil, fmt.Errorf("verify: %w", ctx.Err())
			}
			if err == nil {
				continue
			}
			// Only on failure, check the original so the report says whether
			// the migration caused it.
			_, baseline := run(ctx, root, step.args)
			failures = append(failures, Failure{Package: pkg, Step: step.name, Output: out, AlreadyFailing: baseline != nil})
			break
		}
	}
	return failures, nil
}

func run(ctx context.Context, dir string, args []string) (string, error) {
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return string(out), err
}
