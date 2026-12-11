package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

var errSourceChanged = errors.New("source changed")

type writeError struct {
	Written []string `json:"written"`
	Err     error    `json:"-"`
}

func (e *writeError) Error() string {
	return fmt.Sprintf("migrate: %v; files already written: %v", e.Err, e.Written)
}
func (e *writeError) Unwrap() error { return e.Err }

// writeSources stages every replacement before changing any target. Each rename
// is atomic; a multi-file migration is not a filesystem transaction.
func writeSources(ctx context.Context, root string, sources, files map[string][]byte, changes []change) (written []string, err error) {
	written = []string{}
	defer func() {
		if err != nil {
			err = &writeError{Written: written, Err: err}
		}
	}()
	check := func(name string) error {
		target := filepath.Join(root, filepath.FromSlash(name))
		info, statErr := os.Lstat(target)
		before, existed := sources[name]
		if !existed && os.IsNotExist(statErr) {
			return nil
		}
		if statErr != nil {
			return fmt.Errorf("%w since analysis: %s: %w", errSourceChanged, name, statErr)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("refusing non-regular target: %s", name)
		}
		current, readErr := os.ReadFile(target)
		if readErr != nil {
			return readErr
		}
		if !existed || !bytes.Equal(before, current) {
			return fmt.Errorf("%w since analysis: %s", errSourceChanged, name)
		}
		return nil
	}
	names := make([]string, 0, len(sources))
	for name := range sources {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if ctx.Err() != nil {
			return written, ctx.Err()
		}
		if err := check(name); err != nil {
			return written, err
		}
	}
	staged := map[string]string{}
	defer func() {
		for _, temp := range staged {
			os.Remove(temp)
		}
	}()
	for _, c := range changes {
		if ctx.Err() != nil {
			return written, ctx.Err()
		}
		if err := check(c.Path); err != nil {
			return written, err
		}
		if c.Deleted {
			continue
		}
		target := filepath.Join(root, filepath.FromSlash(c.Path))
		mode := os.FileMode(0o644)
		if info, err := os.Stat(target); err == nil {
			mode = info.Mode().Perm()
		}
		temp, err := os.CreateTemp(filepath.Dir(target), ".unsuite-*")
		if err != nil {
			return written, err
		}
		staged[c.Path] = temp.Name()
		if err := temp.Chmod(mode); err != nil {
			temp.Close()
			return written, err
		}
		if _, err := temp.Write(files[c.Path]); err != nil {
			temp.Close()
			return written, err
		}
		if err := temp.Sync(); err != nil {
			temp.Close()
			return written, err
		}
		if err := temp.Close(); err != nil {
			return written, err
		}
	}
	for _, c := range changes {
		if ctx.Err() != nil {
			return written, ctx.Err()
		}
		if err := check(c.Path); err != nil {
			return written, err
		}
		target := filepath.Join(root, filepath.FromSlash(c.Path))
		if c.Deleted {
			err = os.Remove(target)
		} else {
			err = os.Rename(staged[c.Path], target)
		}
		if err != nil {
			return written, err
		}
		written = append(written, c.Path)
	}
	return written, nil
}
