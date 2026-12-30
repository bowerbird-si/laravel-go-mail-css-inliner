package mailcssinliner_test

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"golang.org/x/net/html"

	"github.com/bowerbird-si/laravel-go-mail-css-inliner"
)

type fixtureFile struct {
	Cases []fixtureCase `json:"cases"`
}

type fixtureCase struct {
	ID  string        `json:"id"`
	In  fixtureInput  `json:"in"`
	Out fixtureOutput `json:"out"`
}

type fixtureInput struct {
	HTML        *string           `json:"html"`
	CSSFiles    []cssFileInput    `json:"css_files"`
	LinkedFiles map[string]string `json:"linked_files"`
}

type cssFileInput struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

type fixtureOutput struct {
	HTML   *string     `json:"html"`
	DOM    *domSummary `json:"dom"`
	Throws *phpThrows  `json:"throws"`
}

type phpThrows struct {
	Class string `json:"class"`
}

type domSummary struct {
	StyledElements []styledElement     `json:"styled_elements"`
	StyleTagCount  int                 `json:"style_tag_count"`
	RemainingLinks []map[string]string `json:"remaining_links"`
}

type styledElement struct {
	Tag          string            `json:"tag"`
	ID           *string           `json:"id"`
	Class        *string           `json:"class"`
	Declarations map[string]string `json:"declarations"`
}

func loadFixture(t *testing.T, name string) []fixtureCase {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "conformance", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	var parsed fixtureFile
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("parse fixture %s: %v", name, err)
	}
	return parsed.Cases
}

func findCase(t *testing.T, file, id string) fixtureCase {
	t.Helper()
	for _, c := range loadFixture(t, file) {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("fixture case %q not found in %s", id, file)
	return fixtureCase{}
}

func runFixtureCase(t *testing.T, c fixtureCase) (string, error) {
	t.Helper()
	dir := t.TempDir()
	var opts []mailcssinliner.Option

	for _, f := range c.In.CSSFiles {
		dest := filepath.Join(dir, "configured", filepath.FromSlash(f.Path))
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			t.Fatalf("mkdir configured css: %v", err)
		}
		if err := os.WriteFile(dest, []byte(f.Content), 0o600); err != nil {
			t.Fatalf("write configured css: %v", err)
		}
		opts = append(opts, mailcssinliner.WithCSSFile(dest))
	}

	if len(c.In.LinkedFiles) > 0 {
		linkRoot := filepath.Join(dir, "linked")
		for relPath, content := range c.In.LinkedFiles {
			dest := filepath.Join(linkRoot, filepath.FromSlash(relPath))
			if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
				t.Fatalf("mkdir linked css: %v", err)
			}
			if err := os.WriteFile(dest, []byte(content), 0o600); err != nil {
				t.Fatalf("write linked css: %v", err)
			}
		}
		opts = append(opts, mailcssinliner.WithAllowedLinkDir(linkRoot))
	}

	inliner, err := mailcssinliner.New(opts...)
	if err != nil {
		return "", err
	}
	defer func() { _ = inliner.Close() }()

	if c.In.HTML == nil {
		t.Fatalf("case %q missing html input", c.ID)
	}
	return inliner.Inline(*c.In.HTML)
}

func inspectGoHTML(t *testing.T, markup string) domSummary {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(markup))
	if err != nil {
		t.Fatalf("parse output html: %v", err)
	}
	summary := domSummary{
		StyledElements: []styledElement{},
		RemainingLinks: []map[string]string{},
	}

	stack := []*html.Node{doc}
	for len(stack) > 0 {
		node := stack[len(stack)-1]
		stack = stack[:len(stack)-1]

		if node.Type == html.ElementNode {
			tag := strings.ToLower(node.Data)
			var (
				id    *string
				class *string
				style *string
			)
			linkAttrs := map[string]string{}
			for _, a := range node.Attr {
				key := strings.ToLower(a.Key)
				val := a.Val
				switch key {
				case "id":
					if id == nil {
						v := val
						id = &v
					}
				case "class":
					if class == nil {
						v := val
						class = &v
					}
				case "style":
					if style == nil {
						v := val
						style = &v
					}
				}
				if tag == "link" && (key == "rel" || key == "type" || key == "href" || key == "itemprop") {
					if _, exists := linkAttrs[key]; !exists {
						linkAttrs[key] = val
					}
				}
			}

			if tag == "style" {
				summary.StyleTagCount++
			}
			if tag == "link" {
				summary.RemainingLinks = append(summary.RemainingLinks, linkAttrs)
			}
			if style != nil {
				summary.StyledElements = append(summary.StyledElements, styledElement{
					Tag:          tag,
					ID:           id,
					Class:        class,
					Declarations: parseStyleMap(*style),
				})
			}
		}

		for c := node.LastChild; c != nil; c = c.PrevSibling {
			stack = append(stack, c)
		}
	}

	return summary
}

func parseStyleMap(raw string) map[string]string {
	decls := map[string]string{}
	for part := range strings.SplitSeq(raw, ";") {
		trimmed := strings.TrimSpace(part)
		if trimmed == "" {
			continue
		}
		prop, val, ok := strings.Cut(trimmed, ":")
		if !ok {
			continue
		}
		prop = strings.ToLower(strings.TrimSpace(prop))
		val = strings.Join(strings.Fields(val), " ")
		decls[prop] = val
	}
	return decls
}

func normalizeQuotes(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = strings.ReplaceAll(v, `"`, `'`)
	}
	return out
}

func assertCaseMatchesPHP(t *testing.T, c fixtureCase) string {
	t.Helper()
	actualHTML, err := runFixtureCase(t, c)
	if err != nil {
		t.Fatalf("case %q failed unexpectedly: %v", c.ID, err)
	}
	if c.Out.DOM == nil {
		t.Fatalf("case %q missing expected DOM summary", c.ID)
	}
	actualDOM := inspectGoHTML(t, actualHTML)
	expectedDOM := *c.Out.DOM

	if actualDOM.StyleTagCount != expectedDOM.StyleTagCount {
		t.Fatalf("case %q: <style> tag count got %d, want %d\nactual html:\n%s",
			c.ID, actualDOM.StyleTagCount, expectedDOM.StyleTagCount, actualHTML)
	}
	if len(actualDOM.RemainingLinks) != len(expectedDOM.RemainingLinks) {
		t.Fatalf("case %q: remaining <link> count got %d (%v), want %d (%v)\nactual html:\n%s",
			c.ID, len(actualDOM.RemainingLinks), actualDOM.RemainingLinks,
			len(expectedDOM.RemainingLinks), expectedDOM.RemainingLinks, actualHTML)
	}
	for i := range actualDOM.RemainingLinks {
		if !maps.Equal(actualDOM.RemainingLinks[i], expectedDOM.RemainingLinks[i]) {
			t.Fatalf("case %q: remaining <link>[%d] got %v, want %v\nactual html:\n%s",
				c.ID, i, actualDOM.RemainingLinks[i], expectedDOM.RemainingLinks[i], actualHTML)
		}
	}
	if len(actualDOM.StyledElements) != len(expectedDOM.StyledElements) {
		t.Fatalf("case %q: styled element count got %d (%+v), want %d (%+v)\nactual html:\n%s",
			c.ID, len(actualDOM.StyledElements), actualDOM.StyledElements,
			len(expectedDOM.StyledElements), expectedDOM.StyledElements, actualHTML)
	}
	for i := range actualDOM.StyledElements {
		got := actualDOM.StyledElements[i]
		want := expectedDOM.StyledElements[i]
		if got.Tag != want.Tag || !ptrEqual(got.ID, want.ID) || !ptrEqual(got.Class, want.Class) {
			t.Fatalf("case %q: styled element[%d] identity got (%q, %v, %v), want (%q, %v, %v)",
				c.ID, i, got.Tag, got.ID, got.Class, want.Tag, want.ID, want.Class)
		}
		gotNorm := normalizeQuotes(got.Declarations)
		wantNorm := normalizeQuotes(want.Declarations)
		if !reflect.DeepEqual(gotNorm, wantNorm) {
			phpHTML := ""
			if c.Out.HTML != nil {
				phpHTML = *c.Out.HTML
			}
			t.Fatalf("case %q: style declarations mismatch on <%s>\ngot:  %v\nwant: %v\nactual html:\n%s\nphp html:\n%s",
				c.ID, got.Tag, gotNorm, wantNorm, actualHTML, phpHTML)
		}
	}
	return actualHTML
}

func ptrEqual(a, b *string) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func TestStyleTagsMatchPHPFixtures(t *testing.T) {
	passthroughTexts := map[string]string{
		"style:no-css":          "No styles here",
		"style:empty-style-tag": "Empty style",
	}
	for _, c := range loadFixture(t, "style-tags.json") {
		if c.ID == "style:empty-html" {
			continue
		}
		t.Run(c.ID, func(t *testing.T) {
			out := assertCaseMatchesPHP(t, c)
			if wantText, ok := passthroughTexts[c.ID]; ok {
				if !strings.Contains(out, "<p>"+wantText+"</p>") {
					t.Fatalf("case %q: expected preserved paragraph %q in output:\n%s", c.ID, wantText, out)
				}
			}
		})
	}
}

func TestImportantCascadeMatchesPHPFixtures(t *testing.T) {
	for _, id := range []string{
		"style:important-overrides-specificity",
		"style:important-vs-existing-inline",
		"style:important-both-stylesheet-and-inline",
	} {
		t.Run(id, func(t *testing.T) {
			c := findCase(t, "style-tags.json", id)
			assertCaseMatchesPHP(t, c)
		})
	}
}

func TestEmptyHTMLReturnsEmptyStringWithoutError(t *testing.T) {
	c := findCase(t, "style-tags.json", "style:empty-html")
	if c.Out.Throws == nil || c.Out.Throws.Class != "ValueError" {
		t.Fatalf("expected PHP fixture to record ValueError, got %+v", c.Out.Throws)
	}
	out, err := runFixtureCase(t, c)
	if err != nil {
		t.Fatalf("expected empty HTML to succeed cleanly, got %v", err)
	}
	if out != "" {
		t.Fatalf("expected empty string, got %q", out)
	}
}

func TestUTF8EntitiesAndMSOCommentsPreserved(t *testing.T) {
	c := findCase(t, "style-tags.json", "style:utf8-entities-comments")
	out := assertCaseMatchesPHP(t, c)
	for _, snippet := range []string{
		"<!-- comment -->",
		"<!--[if mso]><table><tr><td>MSO</td></tr></table><![endif]-->",
		"Héllo 世界",
		"&amp;",
		"€10",
	} {
		if !strings.Contains(out, snippet) {
			t.Fatalf("expected output to contain %q\nactual html:\n%s", snippet, out)
		}
	}
}

func TestMediaQueriesPreservedInStyleTag(t *testing.T) {
	c1 := findCase(t, "style-tags.json", "style:basic-with-media")
	out1 := assertCaseMatchesPHP(t, c1)
	if !strings.Contains(out1, "@media (max-width: 768px)") {
		t.Fatalf("@media rule missing from output: %s", out1)
	}

	c2 := findCase(t, "style-tags.json", "style:media-queries-only")
	out2 := assertCaseMatchesPHP(t, c2)
	if !strings.Contains(out2, "@media (max-width: 600px)") || !strings.Contains(out2, "prefers-color-scheme: dark") {
		t.Fatalf("@media rules missing from media-queries-only output: %s", out2)
	}
}

func TestCSSFilesMatchPHPFixtures(t *testing.T) {
	for _, c := range loadFixture(t, "css-files.json") {
		t.Run(c.ID, func(t *testing.T) {
			out := assertCaseMatchesPHP(t, c)
			if c.ID == "files:no-matching-selectors" && !strings.Contains(out, "<p>Unmatched</p>") {
				t.Fatalf("case %q: expected preserved paragraph text in output:\n%s", c.ID, out)
			}
		})
	}
}

func TestLinkTagsMatchPHPFixtures(t *testing.T) {
	for _, c := range loadFixture(t, "link-tags.json") {
		t.Run(c.ID, func(t *testing.T) {
			assertCaseMatchesPHP(t, c)
		})
	}
}

func TestMailHTMLFixturesMatchPHP(t *testing.T) {
	for _, c := range loadFixture(t, "mail-messages.json") {
		if c.In.HTML == nil || c.Out.Throws != nil {
			continue
		}
		t.Run(c.ID, func(t *testing.T) {
			assertCaseMatchesPHP(t, c)
		})
	}
}

func TestDataCSSInlineIgnoreSkipped(t *testing.T) {
	inliner, err := mailcssinliner.New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	htmlInput := `<!DOCTYPE html><html><head>
		<style data-css-inline="ignore">p { color: red; }</style>
		<style>.active { font-weight: bold; }</style>
	</head><body>
		<p class="active">Styled</p>
		<p class="active" data-css-inline="ignore">Ignored</p>
	</body></html>`

	out, err := inliner.Inline(htmlInput)
	if err != nil {
		t.Fatalf("Inline: %v", err)
	}
	dom := inspectGoHTML(t, out)
	if len(dom.StyledElements) != 1 {
		t.Fatalf("expected 1 styled element, got %d (%+v)\nhtml:\n%s", len(dom.StyledElements), dom.StyledElements, out)
	}
	if got := dom.StyledElements[0].Declarations["font-weight"]; got != "bold" {
		t.Fatalf("expected font-weight: bold, got %q", got)
	}
	if _, hasColor := dom.StyledElements[0].Declarations["color"]; hasColor {
		t.Fatalf("ignored <style> block should not have been inlined: %s", out)
	}
}

func TestCustomStylesheetLoaderReplacesFilesystem(t *testing.T) {
	stylesheets := map[string]string{
		"virtual/brand.css": "h1 { color: #224466; }",
	}
	loader := mailcssinliner.StylesheetLoaderFunc(func(href string, maxBytes int) (string, error) {
		css, ok := stylesheets[href]
		if !ok {
			return "", mailcssinliner.LoaderError(href, os.ErrNotExist)
		}
		if len(css) > maxBytes {
			return "", mailcssinliner.ErrCSSTooLarge
		}
		return css, nil
	})

	inliner, err := mailcssinliner.New(mailcssinliner.WithStylesheetLoader(loader))
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	out, err := inliner.Inline(`<!DOCTYPE html><html><head><link rel="stylesheet" href="virtual/brand.css"></head><body><h1>Hello</h1></body></html>`)
	if err != nil {
		t.Fatalf("Inline: %v", err)
	}
	dom := inspectGoHTML(t, out)
	if len(dom.RemainingLinks) != 0 {
		t.Fatalf("expected link tag to be stripped, got %v", dom.RemainingLinks)
	}
	if len(dom.StyledElements) != 1 || dom.StyledElements[0].Declarations["color"] != "#224466" {
		t.Fatalf("unexpected styled elements: %+v", dom.StyledElements)
	}
}

func TestInlinerOptionsControlOutputFormattingAndTagRetention(t *testing.T) {
	inliner, err := mailcssinliner.New(
		mailcssinliner.WithKeepStyleTags(false),
		mailcssinliner.WithKeepClasses(false),
		mailcssinliner.WithKeepIDs(false),
		mailcssinliner.WithMinifyCSS(true),
	)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	out, err := inliner.Inline(`<!DOCTYPE html><html><head><style>.lead { color: #111; font-size: 16px; }</style></head><body><p id="intro" class="lead">Hi</p></body></html>`)
	if err != nil {
		t.Fatalf("Inline: %v", err)
	}
	if strings.Contains(out, "<style>") {
		t.Fatalf("expected <style> tag to be removed when KeepStyleTags=false: %s", out)
	}
	if strings.Contains(out, `class="`) || strings.Contains(out, `id="`) {
		t.Fatalf("expected class and id attributes to be removed: %s", out)
	}
	if !strings.Contains(out, `style="color:#111;font-size:16px"`) && !strings.Contains(out, `style="font-size:16px;color:#111"`) {
		t.Fatalf("expected minified style attribute, got: %s", out)
	}
}

func TestStylesheetLinkBeforeRetainedLinkSucceeds(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "theme.css"), []byte("p { color: #0f766e; }"), 0o600); err != nil {
		t.Fatalf("write theme.css: %v", err)
	}
	inliner, err := mailcssinliner.New(mailcssinliner.WithAllowedLinkDir(dir))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer func() { _ = inliner.Close() }()

	htmlInput := `<!DOCTYPE html><html><head>` +
		`<link rel="stylesheet" href="theme.css">` +
		`<link itemprop="target" href="https://example.test/watch?id=1">` +
		`</head><body><p>Hello</p></body></html>`

	out, err := inliner.Inline(htmlInput)
	if err != nil {
		t.Fatalf("Inline failed when stylesheet link precedes retained link: %v", err)
	}
	dom := inspectGoHTML(t, out)
	if len(dom.RemainingLinks) != 1 || dom.RemainingLinks[0]["itemprop"] != "target" {
		t.Fatalf("expected retained itemprop link only, got %+v", dom.RemainingLinks)
	}
	if len(dom.StyledElements) != 1 || dom.StyledElements[0].Declarations["color"] != "#0f766e" {
		t.Fatalf("expected inlined color #0f766e, got %+v", dom.StyledElements)
	}
}

func TestStyleMediaAndPremailerIgnoreAttributesMatchPHP(t *testing.T) {
	inliner, err := mailcssinliner.New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	htmlInput := `<!DOCTYPE html><html><head>` +
		`<style media="screen">.screen { color: #1d4ed8; }</style>` +
		`<style data-premailer="ignore">.pm { font-weight: bold; }</style>` +
		`</head><body><p class="screen pm">Hello</p></body></html>`

	out, err := inliner.Inline(htmlInput)
	if err != nil {
		t.Fatalf("Inline failed: %v", err)
	}
	dom := inspectGoHTML(t, out)
	if len(dom.StyledElements) != 1 {
		t.Fatalf("expected 1 styled element, got %+v", dom.StyledElements)
	}
	if dom.StyledElements[0].Declarations["color"] != "#1d4ed8" || dom.StyledElements[0].Declarations["font-weight"] != "bold" {
		t.Fatalf("expected both media=screen and data-premailer=ignore style blocks to inline, got %+v", dom.StyledElements[0].Declarations)
	}
}

func TestCSSPrecedenceMultipleStyleRulesOverriddenByConfiguredCSS(t *testing.T) {
	inliner, err := mailcssinliner.New(mailcssinliner.WithCSS("p { color: blue; }"))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	htmlInput := `<!DOCTYPE html><html><head><style>p { color: red; } p { color: green; }</style></head><body><p>Text</p></body></html>`
	out, err := inliner.Inline(htmlInput)
	if err != nil {
		t.Fatalf("Inline: %v", err)
	}
	dom := inspectGoHTML(t, out)
	if len(dom.StyledElements) != 1 || dom.StyledElements[0].Declarations["color"] != "blue" {
		t.Fatalf("expected configured CSS to override multiple equal-specificity <style> rules, got %+v", dom.StyledElements)
	}
}

func TestCommentAndTableTokens(t *testing.T) {
	in, err := mailcssinliner.New()
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	for _, tc := range []struct{ input, want string }{
		{"<p><!-- a &amp; b &#65; &lt; -->&amp;</p>", "<!-- a &amp; b &#65; &lt; -->&amp;"},
		{"<script>let s='<!-- &#65; -->'</script>", "let s='<!-- &#65; -->'"},
		{"<table><caption>c<th>x</th></table>", "<th style="},
		{"<table><tr><td>x</th>z</table>", "<td>xz</td>"},
		{"<pre><td>\n<b>y</b></td>z", "<pre>\n\n<b>y</b>z</pre>"},
		{"<pre>\nx</pre>", "<pre>x</pre>"},
		{"<noscript> x</noscript>y", "<noscript> x</noscript>"},
	} {
		got, err := in.InlineWithCSS(tc.input, "th { color: red }")
		if err != nil || !strings.Contains(got, tc.want) {
			t.Errorf("%q => %q, %v, want %q", tc.input, got, err, tc.want)
		}
	}
}
