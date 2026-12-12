package docs

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "github.com/Go-Unsuite/unsuite/internal/testutil"
)

func TestSiteNavigationAndOutline(t *testing.T) {
	t.Parallel()
	repository, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	binary := filepath.Join(t.TempDir(), "sitegen")
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	build := exec.CommandContext(ctx, "go", "build", "-o", binary, ".")
	build.Dir = filepath.Join(repository, "tools", "sitegen")
	build.Env = append(os.Environ(), "GOPROXY=off", "GOSUMDB=off")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build sitegen: %v\n%s", err, out)
	}
	files := map[string]string{
		"site/index.html":    "<!doctype html><title>Home</title><link rel=\"stylesheet\" href=\"/styles.css\">",
		"site/favicon.svg":   `<svg xmlns="http://www.w3.org/2000/svg"></svg>`,
		"site/theme.js":      "// appearance asset\n",
		"site/docs.js":       "// navigation asset\n",
		"site/styles.css":    "/* styles */\n",
		"docs/README.md":     "# Manual\n\n[Rules](rules/P007.md)\n",
		"docs/rules/P007.md": "# P007: Unknown calls\n\n## What to change\n\nExample.\n\n### Helpers\n\nDetails.\n\n## What to change\n\nAgain.\n",
		"docs/rules/P008.md": "# P008: Fixtures\n\nKeep the correct testing.T.\n",
	}
	for name, body := range files {
		target := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	out := filepath.Join(t.TempDir(), "public")
	command := exec.CommandContext(ctx, binary, "-root", root, "-out", out)
	if log, err := command.CombinedOutput(); err != nil {
		t.Fatalf("build fixture: %v\n%s", err, log)
	}
	read := func(name string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(out, filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	first := read("docs/rules/P007/index.html")
	for _, want := range []string{
		`<details class="doc-menu" open>`,
		`data-section="Rules" open`,
		`href="/docs/rules/P007/" aria-current="page"`,
		`<span class="doc-rule-code">P007</span>`,
		fmt.Sprintf(`<script src="/docs.js?v=%x"></script>`, sha256.Sum256([]byte(files["site/docs.js"]))),
		fmt.Sprintf(`href="/favicon.svg?v=%x"`, sha256.Sum256([]byte(files["site/favicon.svg"]))),
		fmt.Sprintf(`<script src="/theme.js?v=%x"></script>`, sha256.Sum256([]byte(files["site/theme.js"]))),
		`id="theme-mode"`, `id="color-safe"`,
		`id="what-to-change"`, `href="#what-to-change"`,
		`id="what-to-change-1"`, `href="#what-to-change-1"`,
		`href="#helpers" class="doc-outline-child"`,
		`rel="next" href="/docs/rules/P008/"`,
	} {
		if !strings.Contains(first, want) {
			t.Errorf("rule page lacks %q", want)
		}
	}
	if strings.Index(first, `class="doc-menu"`) > strings.Index(first, `class="doc-main"`) {
		t.Error("mobile navigation must precede the article")
	}
	second := read("docs/rules/P008/index.html")
	if !strings.Contains(second, `rel="prev" href="/docs/rules/P007/"`) {
		t.Error("missing previous rule link")
	}
	if strings.Contains(second, `class="doc-outline"`) {
		t.Error("page without sections has an empty outline")
	}
	if read("docs.js") != files["site/docs.js"] {
		t.Error("navigation asset was not copied")
	}
	styleURL := fmt.Sprintf(`href="/styles.css?v=%x"`, sha256.Sum256([]byte(files["site/styles.css"])))
	if !strings.Contains(first, styleURL) || !strings.Contains(read("index.html"), styleURL) {
		t.Error("home and documentation must use the same versioned stylesheet")
	}
}
