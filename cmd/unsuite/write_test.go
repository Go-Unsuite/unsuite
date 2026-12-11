package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteSourcesRefusesChangedAndSymlinkTargets(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"edited", "created", "deleted", "symlink"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			target := filepath.Join(root, "a_test.go")
			sources := map[string][]byte{"a_test.go": []byte("before")}
			switch kind {
			case "edited":
				if err := os.WriteFile(target, []byte("user edit"), 0o600); err != nil {
					t.Fatal(err)
				}
			case "created":
				delete(sources, "a_test.go")
				if err := os.WriteFile(target, []byte("user file"), 0o600); err != nil {
					t.Fatal(err)
				}
			case "symlink":
				other := filepath.Join(root, "other")
				if err := os.WriteFile(other, []byte("before"), 0o600); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(other, target); err != nil {
					t.Fatal(err)
				}
			}
			before := snapshot(t, root)
			written, err := writeSources(context.Background(), root, sources, map[string][]byte{"a_test.go": []byte("after")}, []change{{Path: "a_test.go"}})
			var failed *writeError
			if !errors.As(err, &failed) || len(written) != 0 {
				t.Fatalf("written=%v err=%v", written, err)
			}
			if !strings.Contains(err.Error(), "source changed") && kind != "symlink" {
				t.Error(err)
			}
			after := snapshot(t, root)
			if len(before) != len(after) {
				t.Fatalf("staging files leaked: %v", after)
			}
			for name, data := range before {
				if after[name] != data {
					t.Errorf("changed %s", name)
				}
			}
		})
	}
}

func TestWriteSourcesStagesAllFilesBeforeWriting(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a"), []byte("before"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := writeSources(context.Background(), root, map[string][]byte{"a": []byte("before")}, map[string][]byte{"a": []byte("after"), "missing/b": []byte("new")}, []change{{Path: "a"}, {Path: "missing/b", Created: true}})
	if err == nil {
		t.Fatal("expected staging failure")
	}
	data, err := os.ReadFile(filepath.Join(root, "a"))
	if err != nil || string(data) != "before" {
		t.Fatalf("changed original: %q, %v", data, err)
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 1 {
		t.Fatalf("staging files leaked: %v %v", entries, err)
	}
}

func TestMigratePreservesEditsMadeDuringVerification(t *testing.T) {
	t.Parallel()
	binary := buildUnsuite(t)
	dir := migrationRepository(t, rewardsSample)
	target := filepath.Join(dir, "rewards_test.go")
	const input = `package sample
import (
 "os"
 "testing"
 "github.com/stretchr/testify/suite"
)
type EditSuite struct { suite.Suite }
func (s *EditSuite) TestEdit() {
 if err := os.WriteFile(os.Getenv("UNSUITE_EDIT_FILE"), []byte("package sample\n// user edit\n"), 0600); err != nil { s.T().Fatal(err) }
}
func TestEdit(t *testing.T) { suite.Run(t, new(EditSuite)) }
`
	if err := os.WriteFile(target, []byte(input), 0o600); err != nil {
		t.Fatal(err)
	}
	r := runUnsuiteEnv(t, binary, dir, "0", []string{"UNSUITE_EDIT_FILE=" + target}, "migrate", "--json", "--write", "--verify", "--shuffle=37")
	requireCode(t, r, 2)
	if !strings.Contains(r.stdout, "source changed since analysis") || !strings.Contains(r.stdout, `"written":[]`) {
		t.Errorf("missing write conflict report: %+v", r)
	}
	data, err := os.ReadFile(target)
	if err != nil || string(data) != "package sample\n// user edit\n" {
		t.Fatalf("user edit lost: %q, %v", data, err)
	}
}
