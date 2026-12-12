// Command sitegen builds unsuite.dev: it copies site/ and renders every
// Markdown file under docs/ into a page of its own, so search engines and AI
// search index the manual on the site rather than as files on GitHub. It also
// writes the raw Markdown next to each page, sitemap.xml, robots.txt, llms.txt
// and llms-full.txt. docs/ stays the only source; nothing here is edited by
// hand.
//
//	go run ./tools/sitegen -root . -out _site
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/xml"
	"errors"
	"flag"
	"fmt"
	"html"
	"html/template"
	"io/fs"
	"log"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

const repo = "https://github.com/Go-Unsuite/unsuite"

type page struct {
	Source         string // slash path from the repository root, e.g. docs/cli.md
	URL            string // e.g. /docs/cli/
	Title          string
	Description    string
	Body           template.HTML
	links          []string // resolved link targets, in document order
	markdown       []byte
	Section        string
	Previous, Next *page
	Outline        []heading
}

type heading struct {
	ID, Title string
	Level     int
}

func (p *page) RuleCode() string {
	if path.Dir(p.Source) == "docs/rules" && p.Source != "docs/rules/schema.md" {
		return strings.TrimSuffix(path.Base(p.Source), ".md")
	}
	return ""
}

func (p *page) NavLabel() string {
	switch p.Source {
	case "docs/README.md":
		return "Overview"
	case "docs/tutorial.md":
		return "Tutorial"
	case "docs/how-to.md":
		return "How-to guides"
	case "docs/explanation.md":
		return "How it works"
	case "docs/faq.md":
		return "FAQ"
	case "docs/cli.md":
		return "CLI reference"
	case "docs/rules/schema.md":
		return "Analysis JSON"
	case "docs/plan-schema.md":
		return "Rewrite plan"
	case "docs/agents.md":
		return "Agent instructions"
	case "docs/summary-schema.md":
		return "Compact reports"
	}
	if code := p.RuleCode(); code != "" {
		return strings.TrimPrefix(p.Title, code+": ")
	}
	return p.Title
}

func main() {
	root := flag.String("root", ".", "repository root")
	out := flag.String("out", "_site", "output directory, replaced on each run")
	base := flag.String("base", "https://unsuite.dev", "site origin for canonical URLs")
	flag.Parse()
	if err := build(os.DirFS(*root), *out, strings.TrimSuffix(*base, "/")); err != nil {
		log.Fatal(err)
	}
}

func build(root fs.FS, out, base string) error {
	if err := os.RemoveAll(out); err != nil {
		return err
	}
	site, err := fs.Sub(root, "site")
	if err != nil {
		return err
	}
	if err := os.CopyFS(out, site); err != nil {
		return err
	}
	var pages []*page
	err = fs.WalkDir(root, "docs", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || path.Ext(name) != ".md" {
			return err
		}
		data, err := fs.ReadFile(root, name)
		if err != nil {
			return err
		}
		pages = append(pages, &page{Source: name, URL: pageURL(name), markdown: data})
		return nil
	})
	if err != nil {
		return err
	}
	slices.SortFunc(pages, func(a, b *page) int { return strings.Compare(a.URL, b.URL) })
	md := goldmark.New(
		goldmark.WithExtensions(extension.GFM),
		goldmark.WithParserOptions(parser.WithAutoHeadingID()),
		goldmark.WithRendererOptions(renderer.WithNodeRenderers(util.Prioritized(codeWords{}, 100))),
	)
	// Titles come first: links are rendered with the title of their target.
	docs := map[*page]ast.Node{}
	titles := map[string]string{}
	for _, p := range pages {
		doc := md.Parser().Parse(text.NewReader(p.markdown))
		docs[p] = doc
		walkErr := ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
			if !entering {
				return ast.WalkContinue, nil
			}
			switch n := n.(type) {
			case *ast.Heading:
				if n.Level == 1 && p.Title == "" {
					p.Title = plain(n, p.markdown)
				}
				if n.Level == 2 || n.Level == 3 {
					if id, ok := n.AttributeString("id"); ok {
						if value, ok := id.([]byte); ok {
							p.Outline = append(p.Outline, heading{string(value), plain(n, p.markdown), n.Level})
						}
					}
				}
			case *ast.Paragraph:
				// A short opening line ("Severity: report.") says too little
				// for a search result; the first full paragraph describes.
				if n.Parent() == doc && len(p.Description) < 60 {
					if t := plain(n, p.markdown); p.Description == "" || len(t) >= 60 {
						p.Description = summary(t)
					}
				}
			}
			return ast.WalkContinue, nil
		})
		if walkErr != nil {
			return walkErr
		}
		if p.Title == "" {
			return fmt.Errorf("%s: no top-level heading to use as the page title", p.Source)
		}
		titles[p.URL] = p.Title
	}
	var broken []error
	for _, p := range pages {
		doc := docs[p]
		walkErr := ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
			link, ok := n.(*ast.Link)
			if !entering || !ok {
				return ast.WalkContinue, nil
			}
			original := string(link.Destination)
			dest, err := resolve(root, p.Source, original)
			if err != nil {
				broken = append(broken, err)
			}
			link.Destination = []byte(dest)
			p.links = append(p.links, dest)
			// [examples/verify.md](examples/verify.md) reads as a file name on
			// a web page; name the page instead.
			target, _, _ := strings.Cut(original, "#")
			if title := titles[strings.Split(dest, "#")[0]]; title != "" && strings.HasSuffix(target, ".md") && plain(link, p.markdown) == target {
				link.RemoveChildren(link)
				link.AppendChild(link, ast.NewString([]byte(title)))
			}
			return ast.WalkContinue, nil
		})
		if walkErr != nil {
			return walkErr
		}
		var body bytes.Buffer
		if err := md.Renderer().Render(&body, p.markdown, doc); err != nil {
			return fmt.Errorf("%s: %w", p.Source, err)
		}
		p.Body = template.HTML(body.String()) // goldmark escapes raw HTML by default
	}
	if err := errors.Join(broken...); err != nil {
		return err
	}
	nav := sidebar(pages)
	for _, group := range nav {
		for i, p := range group.Pages {
			p.Section = group.Title
			if i > 0 {
				p.Previous = group.Pages[i-1]
			}
			if i+1 < len(group.Pages) {
				p.Next = group.Pages[i+1]
			}
		}
	}
	for _, p := range pages {
		var html bytes.Buffer
		if err := layout.Execute(&html, map[string]any{"Page": p, "Base": base, "Repo": repo, "Nav": nav}); err != nil {
			return err
		}
		if err := write(out, strings.TrimPrefix(p.URL, "/")+"index.html", html.Bytes()); err != nil {
			return err
		}
		if err := write(out, p.Source, p.markdown); err != nil {
			return err
		}
	}
	if err := versionAssets(out); err != nil {
		return err
	}
	return discovery(out, base, pages)
}

// Fingerprint asset URLs so new HTML does not reuse stale cached assets.
func versionAssets(out string) error {
	var pairs []string
	for _, name := range []string{"styles.css", "docs.js", "favicon.svg", "theme.js"} {
		data, err := os.ReadFile(filepath.Join(out, name))
		if err != nil {
			return err
		}
		pairs = append(pairs, `"/`+name+`"`, fmt.Sprintf(`"/%s?v=%x"`, name, sha256.Sum256(data)))
	}
	replace := strings.NewReplacer(pairs...)
	return filepath.WalkDir(out, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || filepath.Ext(name) != ".html" {
			return nil
		}
		data, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		return os.WriteFile(name, []byte(replace.Replace(string(data))), 0o644)
	})
}

// section is one group of links in the manual's sidebar.
type section struct {
	Title string
	Pages []*page
	Open  bool // rendered expanded; long groups start collapsed
}

// sidebar groups the pages the way the manual reads: the Diataxis pages in
// reading order, then the examples, then each rule. A page not listed here
// still gets its place under Reference, so a new doc is never orphaned.
func sidebar(pages []*page) []section {
	bySource := map[string]*page{}
	for _, p := range pages {
		bySource[p.Source] = p
	}
	placed := map[string]bool{}
	pick := func(sources ...string) []*page {
		var out []*page
		for _, s := range sources {
			if p := bySource[s]; p != nil && !placed[s] {
				placed[s] = true
				out = append(out, p)
			}
		}
		return out
	}
	start := pick("docs/README.md", "docs/tutorial.md", "docs/how-to.md", "docs/explanation.md", "docs/faq.md")
	// Examples follow the order their index lists them in.
	examples := pick("docs/examples/README.md")
	if index := bySource["docs/examples/README.md"]; index != nil {
		for _, link := range index.links {
			for _, p := range pages {
				if p.URL == link && path.Dir(p.Source) == "docs/examples" {
					examples = append(examples, pick(p.Source)...)
				}
			}
		}
	}
	var rules []*page
	for _, p := range pages {
		switch dir := path.Dir(p.Source); {
		case dir == "docs/examples":
			examples = append(examples, pick(p.Source)...)
		case dir == "docs/rules" && p.Source != "docs/rules/schema.md":
			rules = append(rules, pick(p.Source)...)
		}
	}
	reference := pick("docs/cli.md", "docs/rules/schema.md", "docs/plan-schema.md", "docs/agents.md")
	for _, p := range pages {
		reference = append(reference, pick(p.Source)...)
	}
	return []section{{"Manual", start, true}, {"Reference", reference, false}, {"Examples", examples, false}, {"Rules", rules, false}}
}

// discovery writes the files crawlers and AI search look for.
func discovery(out, base string, pages []*page) error {
	type loc struct {
		Loc string `xml:"loc"`
	}
	urls := []loc{{base + "/"}}
	for _, p := range pages {
		urls = append(urls, loc{base + p.URL})
	}
	sitemap, err := xml.MarshalIndent(struct {
		XMLName xml.Name `xml:"urlset"`
		NS      string   `xml:"xmlns,attr"`
		URLs    []loc    `xml:"url"`
	}{NS: "http://www.sitemaps.org/schemas/sitemap/0.9", URLs: urls}, "", "  ")
	if err != nil {
		return err
	}
	robots := "User-agent: *\nAllow: /\n\nSitemap: " + base + "/sitemap.xml\n"
	// llms.txt (llmstxt.org): a summary and a link to the Markdown of each page.
	var llms, full strings.Builder
	llms.WriteString("# unsuite\n\n> unsuite rewrites testify suite tests into plain Go tests. Each test gets its own fixture, and t.Parallel() is added only where the safety rules allow it.\n\n")
	llms.WriteString("Install: `go install github.com/Go-Unsuite/unsuite/cmd/unsuite@latest`. Source: " + repo + "\n\n## Docs\n\n")
	for _, p := range pages {
		fmt.Fprintf(&llms, "- [%s](%s/%s): %s\n", p.Title, base, p.Source, p.Description)
		fmt.Fprintf(&full, "<!-- %s/%s -->\n\n%s\n\n", base, p.Source, bytes.TrimSpace(p.markdown))
	}
	for name, data := range map[string][]byte{
		"sitemap.xml":   append([]byte(xml.Header), append(sitemap, '\n')...),
		"robots.txt":    []byte(robots),
		"llms.txt":      []byte(llms.String()),
		"llms-full.txt": []byte(full.String()),
	} {
		if err := write(out, name, data); err != nil {
			return err
		}
	}
	return nil
}

// pageURL maps docs/cli.md to /docs/cli/ and docs/examples/README.md to
// /docs/examples/.
func pageURL(source string) string {
	dir, file := path.Split(strings.TrimSuffix(source, ".md"))
	if file == "README" {
		return "/" + dir
	}
	return "/" + dir + file + "/"
}

// resolve rewrites a link in source: Markdown under docs/ becomes its page,
// other repository files link to GitHub, and a relative target that does not
// exist is an error.
func resolve(root fs.FS, source, dest string) (string, error) {
	if dest == "" || strings.HasPrefix(dest, "#") || strings.Contains(dest, "://") || strings.HasPrefix(dest, "mailto:") {
		return dest, nil
	}
	target, fragment, _ := strings.Cut(dest, "#")
	if fragment != "" {
		fragment = "#" + fragment
	}
	target = path.Clean(path.Join(path.Dir(source), target))
	info, err := fs.Stat(root, target)
	if err != nil {
		return dest, fmt.Errorf("%s: link %q: %s does not exist", source, dest, target)
	}
	switch {
	case strings.HasPrefix(target, "docs/") && path.Ext(target) == ".md":
		return pageURL(target) + fragment, nil
	case info.IsDir():
		return repo + "/tree/main/" + target + fragment, nil
	default:
		return repo + "/blob/main/" + target + fragment, nil
	}
}

// codeWords renders inline code with each space-separated word in a span, so
// a line can break between words but never at the hyphens of a flag.
type codeWords struct{}

func (codeWords) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(ast.KindCodeSpan, func(w util.BufWriter, source []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		var code strings.Builder
		for c := n.FirstChild(); c != nil; c = c.NextSibling() {
			if t, ok := c.(*ast.Text); ok {
				code.Write(t.Segment.Value(source))
			}
		}
		w.WriteString("<code>")
		for i, word := range strings.Split(code.String(), " ") {
			if i > 0 {
				w.WriteByte(' ')
			}
			if word != "" {
				w.WriteString("<span>" + html.EscapeString(word) + "</span>")
			}
		}
		w.WriteString("</code>")
		return ast.WalkSkipChildren, nil
	})
}

// plain returns the text of n without markup.
func plain(n ast.Node, source []byte) string {
	var b strings.Builder
	_ = ast.Walk(n, func(c ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch c := c.(type) {
		case *ast.Text:
			b.Write(c.Segment.Value(source))
			if c.SoftLineBreak() || c.HardLineBreak() {
				b.WriteByte(' ')
			}
		case *ast.String:
			b.Write(c.Value)
		}
		return ast.WalkContinue, nil
	})
	return strings.Join(strings.Fields(b.String()), " ")
}

// summary cuts s to a meta description of at most 160 characters, at a word.
func summary(s string) string {
	const limit = 160
	if len(s) <= limit {
		return s
	}
	cut := strings.LastIndexByte(s[:limit-1], ' ')
	if cut < 0 {
		cut = limit - 1
	}
	return strings.TrimRight(s[:cut], ",;:") + "…"
}

func write(out, name string, data []byte) error {
	file := filepath.Join(out, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	return os.WriteFile(file, data, 0o644)
}

var layout = template.Must(template.New("page").Funcs(template.FuncMap{
	"has": func(pages []*page, url string) bool {
		return slices.ContainsFunc(pages, func(p *page) bool { return p.URL == url })
	},
}).Parse(`<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>{{.Page.Title}} · unsuite</title>
  <meta name="description" content="{{.Page.Description}}">
  <link rel="canonical" href="{{.Base}}{{.Page.URL}}">
  <link rel="alternate" type="text/markdown" href="/{{.Page.Source}}">
  <meta property="og:title" content="{{.Page.Title}}">
  <meta property="og:description" content="{{.Page.Description}}">
  <meta property="og:url" content="{{.Base}}{{.Page.URL}}">
  <meta property="og:type" content="article">
  <meta name="theme-color" content="#f6f3eb">
  <link rel="icon" href="/favicon.svg" type="image/svg+xml">
  <link rel="preconnect" href="https://fonts.googleapis.com">
  <link rel="preconnect" href="https://fonts.gstatic.com" crossorigin>
  <link rel="stylesheet" href="https://fonts.googleapis.com/css2?family=Bricolage+Grotesque:opsz,wght@12..96,600;12..96,700&amp;family=IBM+Plex+Mono:wght@400;500&amp;family=Instrument+Sans:wght@400;500;600&amp;display=swap">
  <script src="/theme.js"></script>
  <link rel="stylesheet" href="/styles.css">
  <link rel="preload" as="script" href="/docs.js">
</head>
<body>
  <a class="skip" href="#content">Skip to content</a>
  <header class="top">
    <div class="wrap">
      <a class="brand" href="/">
        <svg viewBox="0 0 32 32" aria-hidden="true">
          <rect x="3" y="5" width="11" height="22" fill="none" stroke="currentColor" stroke-width="2"/>
          <rect class="logo-fill" x="18" y="5" width="11" height="22"/>
        </svg>
        unsuite
      </a>
      <nav aria-label="Sections">
        <a href="/docs/">Docs</a>
        <a href="/docs/examples/">Examples</a>
        <a href="/docs/cli/">CLI</a>
        <a href="{{.Repo}}">GitHub</a>
      </nav>
      <details class="appearance" hidden>
        <summary>Appearance</summary>
        <div class="appearance-panel">
          <label for="theme-mode">Theme</label>
          <select id="theme-mode">
            <option value="system">System</option>
            <option value="light">Light</option>
            <option value="dark">Dark</option>
          </select>
          <label class="color-safe"><input id="color-safe" type="checkbox"> Color-safe palette</label>
          <p>Neutral code colors and a blue accent.</p>
        </div>
      </details>
    </div>
  </header>
  <main id="content">
    <div class="wrap">
      <div class="doc-layout">
        <details class="doc-menu" open>
          <summary class="doc-menu-toggle">Browse documentation <span>{{.Page.Section}}</span></summary>
          <nav class="doc-nav" aria-label="Documentation">
            <p class="doc-nav-label">The unsuite manual</p>
{{- $current := .Page.URL}}
{{- range .Nav}}
          <details data-section="{{.Title}}"{{if or .Open (has .Pages $current)}} open{{end}}>
            <summary>{{.Title}} <span class="doc-nav-count" aria-hidden="true">{{len .Pages}}</span></summary>
            <ul>
{{- range .Pages}}
              <li><a href="{{.URL}}"{{if eq .URL $current}} aria-current="page"{{end}}>{{if .RuleCode}}<span class="doc-rule-code">{{.RuleCode}}</span>{{end}}<span>{{.NavLabel}}</span></a></li>
{{- end}}
            </ul>
          </details>
{{- end}}
          </nav>
        </details>
        <script src="/docs.js"></script>
        <div class="doc-main">
          <nav class="doc-crumbs" aria-label="Breadcrumb"><a href="/docs/">Documentation</a><span aria-hidden="true">/</span><span>{{.Page.Section}}</span></nav>
          <article class="doc">
{{.Page.Body}}
          </article>
          <div class="doc-source"><a href="{{.Repo}}/edit/main/{{.Page.Source}}">Edit this page <span aria-hidden="true">↗</span></a><a href="/{{.Page.Source}}">View Markdown</a></div>
          {{if or .Page.Previous .Page.Next}}<nav class="doc-pagination" aria-label="Adjacent pages">
            {{with .Page.Previous}}<a rel="prev" href="{{.URL}}"><span>← Previous</span><strong>{{if .RuleCode}}{{.RuleCode}} · {{end}}{{.NavLabel}}</strong></a>{{end}}
            {{with .Page.Next}}<a rel="next" href="{{.URL}}"><span>Next →</span><strong>{{if .RuleCode}}{{.RuleCode}} · {{end}}{{.NavLabel}}</strong></a>{{end}}
          </nav>{{end}}
        </div>
        {{if .Page.Outline}}<aside class="doc-outline" aria-label="On this page">
          <p>On this page</p>
          <nav aria-label="Page outline">
          {{range .Page.Outline}}<a href="#{{.ID}}"{{if eq .Level 3}} class="doc-outline-child"{{end}}>{{.Title}}</a>{{end}}
          </nav>
        </aside>{{end}}
      </div>
    </div>
  </main>
  <footer class="foot">
    <div class="wrap">
      <p><a href="{{.Repo}}">github.com/Go-Unsuite/unsuite</a></p>
      <p>&copy; 2026 mchau. Licensed under the <a href="{{.Repo}}/blob/main/LICENSE">MIT License</a>.</p>
    </div>
  </footer>
</body>
</html>
`))
