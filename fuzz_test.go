package mailcssinliner_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/net/html"

	"github.com/bowerbird-si/laravel-go-mail-css-inliner"
)

func FuzzInlineHTML(f *testing.F) {
	seeds := []struct {
		html string
		css  string
	}{
		{`<!DOCTYPE html><html><head><style>p { color: #111; }</style></head><body><p>Hello</p></body></html>`, ""},
		{`<html><head><style>@media (max-width:600px){.a{width:100%}}</style></head><body><div class="a">x</div></body></html>`, `.a { color: blue; }`},
		{`<html><body><p style="color: blue !important;">Hi</p></body></html>`, `p { color: red !important; }`},
		{`<html><head><style>p { \22 onclick=alert(1): 1; }</style></head><body><p>x</p></body></html>`, ""},
		{`<html><body><p pr-el-id="0">x</p></body></html>`, `p { color: green; }`},
		{`<html><head><link rel="stylesheet" href="../etc/passwd"></head><body><p>x</p></body></html>`, ""},
		{`<html><head><link rel="stylesheet" href="https://example.test/a.css"></head><body><p>x</p></body></html>`, ""},
		{`<!--><!--><p>comment</p><!-- --!>`, `p { margin: 0; }`},
		{"", ""},
	}
	for _, s := range seeds {
		f.Add(s.html, s.css)
	}

	inliner, err := mailcssinliner.New(
		mailcssinliner.WithMaxHTMLBytes(64*1024),
		mailcssinliner.WithMaxOutputBytes(128*1024),
		mailcssinliner.WithMaxCSSBytes(32*1024),
		mailcssinliner.WithMaxElements(512),
		mailcssinliner.WithMaxNestingDepth(32),
	)
	if err != nil {
		f.Fatalf("New: %v", err)
	}

	f.Fuzz(func(t *testing.T, inputHTML, extraCSS string) {
		out, err := inliner.InlineWithCSS(inputHTML, extraCSS)
		if err != nil {
			return
		}
		if len(out) > 128*1024 {
			t.Fatalf("output exceeded MaxOutputBytes: %d", len(out))
		}
		if out != "" {
			if _, parseErr := html.Parse(strings.NewReader(out)); parseErr != nil {
				t.Fatalf("output HTML failed to parse: %v", parseErr)
			}
		}
	})
}

func FuzzResolveAllowedLink(f *testing.F) {
	seeds := []string{
		"ok.css",
		"sub/theme.css",
		"../secret.css",
		"/etc/passwd",
		`..\secret.css`,
		"https://example.test/a.css",
		"//example.test/a.css",
		"file:///etc/passwd",
		"data:text/css,p{color:red}",
		"ok.css\x00",
		"ok.css\n",
		"C:ok.css",
		"",
		"   ",
	}
	for _, s := range seeds {
		f.Add(s)
	}

	root := f.TempDir()
	allowed := filepath.Join(root, "allowed")
	if err := os.MkdirAll(filepath.Join(allowed, "sub"), 0o755); err != nil {
		f.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(allowed, "ok.css"), []byte("p { color: green; }"), 0o600); err != nil {
		f.Fatalf("write ok.css: %v", err)
	}
	if err := os.WriteFile(filepath.Join(allowed, "sub", "theme.css"), []byte("p { color: blue; }"), 0o600); err != nil {
		f.Fatalf("write theme.css: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "secret.css"), []byte("p { color: red; }"), 0o600); err != nil {
		f.Fatalf("write secret.css: %v", err)
	}

	inliner, err := mailcssinliner.New(mailcssinliner.WithAllowedLinkDir(allowed))
	if err != nil {
		f.Fatalf("New: %v", err)
	}
	f.Cleanup(func() { _ = inliner.Close() })

	f.Fuzz(func(t *testing.T, href string) {
		doc := `<html><head><link rel="stylesheet" href="` + html.EscapeString(href) + `"></head><body><p>Hi</p></body></html>`
		out, err := inliner.Inline(doc)
		if err != nil {
			return
		}
		if strings.Contains(out, "color: red") {
			t.Fatalf("href %q escaped allowed directory and loaded secret.css", href)
		}
	})
}
