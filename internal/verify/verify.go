// Package verify checks rewritten packages with go vet and go test before
// any file is written.
package verify

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"sync"
	"time"
)

// Failure is a package whose rewritten files did not pass verification.
type Failure struct {
	// Package is the slash-separated directory relative to the root.
	Package string `json:"package"`
	// Step is "vet" or "test".
	Step   string `json:"step"`
	Output string `json:"output"`
	// AlreadyFailing is true when the original package also fails the same step.
	AlreadyFailing bool   `json:"already_failing"`
	Seed           string `json:"seed,omitempty"`
	BaselineOutput string `json:"baseline_output,omitempty"`
}

// Options controls verification. Jobs defaults to one; Seed defaults to a
// random seed shared by rewritten and baseline tests.
type Options struct {
	Count int
	Jobs  int
	Seed  string
	// Progress can be called concurrently when Jobs is greater than one.
	Progress func(pkg, step string)
}

// Packages checks each package containing a changed file with go vet and
// go test -race -shuffle=on -count=count. Changed files are supplied through
// -overlay, so the working tree is never modified. Files maps slash-separated
// paths relative to root to their new contents; nil deletes the file.
func Packages(ctx context.Context, root string, files map[string][]byte, count int) ([]Failure, error) {
	return PackagesWithOptions(ctx, root, files, Options{Count: count})
}

func PackagesWithOptions(ctx context.Context, root string, files map[string][]byte, options Options) ([]Failure, error) {
	if options.Count < 1 || options.Jobs < 0 {
		return nil, fmt.Errorf("verify: count must be positive and jobs must not be negative")
	}
	if options.Jobs == 0 {
		options.Jobs = 1
	}
	if options.Seed == "" {
		options.Seed = strconv.FormatInt(rand.Int64(), 10)
	}
	if _, err := strconv.ParseInt(options.Seed, 10, 64); err != nil {
		return nil, fmt.Errorf("verify: invalid shuffle seed %q", options.Seed)
	}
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
	results := make([]*Failure, len(packages))
	var wg sync.WaitGroup
	jobs := make(chan int)
	for range min(options.Jobs, len(packages)) {
		wg.Go(func() {
			for i := range jobs {
				if ctx.Err() == nil {
					results[i] = checkPackage(ctx, root, overlayFile, packages[i], options)
				}
			}
		})
	}
dispatch:
	for i := range packages {
		select {
		case jobs <- i:
		case <-ctx.Done():
			break dispatch
		}
	}
	close(jobs)
	wg.Wait()
	if ctx.Err() != nil {
		return nil, fmt.Errorf("verify: %w", ctx.Err())
	}
	failures := []Failure{}
	for _, f := range results {
		if f != nil {
			failures = append(failures, *f)
		}
	}
	return failures, nil
}

func checkPackage(ctx context.Context, root, overlayFile, pkg string, options Options) *Failure {
	pattern := "./" + pkg
	for _, step := range []struct {
		name string
		args []string
	}{
		{"vet", []string{"vet", pattern}},
		{"test", []string{"test", "-race", "-shuffle=" + options.Seed, "-count=" + strconv.Itoa(options.Count), pattern}},
	} {
		if options.Progress != nil {
			options.Progress(pkg, step.name)
		}
		out, err := run(ctx, root, append([]string{step.args[0], "-overlay=" + overlayFile}, step.args[1:]...))
		if ctx.Err() != nil {
			return nil
		}
		if err == nil {
			continue
		}
		if options.Progress != nil {
			options.Progress(pkg, "baseline "+step.name)
		}
		baselineOut, baseline := run(ctx, root, step.args)
		f := &Failure{Package: pkg, Step: step.name, Output: out, AlreadyFailing: baseline != nil, BaselineOutput: baselineOut}
		if step.name == "test" {
			f.Seed = options.Seed
		}
		return f
	}
	return nil
}

func run(ctx context.Context, dir string, args []string) (string, error) {
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = dir
	cmd.WaitDelay = time.Second
	prepareCommand(cmd)
	out, err := cmd.CombinedOutput()
	return string(out), err
}
