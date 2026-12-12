package mailcssinliner_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/bowerbird-si/laravel-go-mail-css-inliner"
)

func TestRejectsLocalLinkWhenNoAllowedDirsConfigured(t *testing.T) {
	dir := t.TempDir()
	cssPath := filepath.Join(dir, "secret.css")
	if err := os.WriteFile(cssPath, []byte("p { color: red; }"), 0o600); err != nil {
		t.Fatalf("write css: %v", err)
	}

	inliner, err := mailcssinliner.New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	_, err = inliner.Inline(`<html><head><link rel="stylesheet" href="secret.css"></head><body><p>Hi</p></body></html>`)
	if !errors.Is(err, mailcssinliner.ErrDisallowedStylesheetPath) {
		t.Fatalf("expected ErrDisallowedStylesheetPath, got %v", err)
	}
}

func TestRejectsPathTraversalAndAbsoluteAndSiblingPrefix(t *testing.T) {
	root := t.TempDir()
	allowed := filepath.Join(root, "assets")
	sibling := filepath.Join(root, "assets-secret")
	if err := os.MkdirAll(allowed, 0o755); err != nil {
		t.Fatalf("mkdir allowed: %v", err)
	}
	if err := os.MkdirAll(sibling, 0o755); err != nil {
		t.Fatalf("mkdir sibling: %v", err)
	}
	outsideCSS := filepath.Join(root, "outside.css")
	siblingCSS := filepath.Join(sibling, "leak.css")
	insideCSS := filepath.Join(allowed, "ok.css")
	for p, body := range map[string]string{
		outsideCSS: "p { color: red; }",
		siblingCSS: "p { color: red; }",
		insideCSS:  "p { color: green; }",
	} {
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatalf("write %s: %v", p, err)
		}
	}

	inliner, err := mailcssinliner.New(mailcssinliner.WithAllowedLinkDir(allowed))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer func() { _ = inliner.Close() }()

	badHrefs := []string{
		"../outside.css",
		"sub/../../outside.css",
		"../assets-secret/leak.css",
		outsideCSS,
		insideCSS,
		`..\outside.css`,
		"ok.css\x00.txt",
		"ok.css\n",
		"C:ok.css",
		"",
		"   ",
	}
	for _, href := range badHrefs {
		html := fmt.Sprintf(`<html><head><link rel="stylesheet" href=%q></head><body><p>Hi</p></body></html>`, href)
		_, err := inliner.Inline(html)
		if !errors.Is(err, mailcssinliner.ErrDisallowedStylesheetPath) && !errors.Is(err, mailcssinliner.ErrRemoteStylesheetDisabled) {
			t.Fatalf("href %q: expected disallowed/remote error, got %v", href, err)
		}
	}

	// Missing href attribute must also fail closed.
	_, err = inliner.Inline(`<html><head><link rel="stylesheet"></head><body><p>Hi</p></body></html>`)
	if !errors.Is(err, mailcssinliner.ErrDisallowedStylesheetPath) {
		t.Fatalf("missing href: expected ErrDisallowedStylesheetPath, got %v", err)
	}

	// Valid relative path inside allowed dir succeeds.
	out, err := inliner.Inline(`<html><head><link rel="stylesheet" href="ok.css"></head><body><p>Hi</p></body></html>`)
	if err != nil {
		t.Fatalf("valid relative href failed: %v", err)
	}
	if !strings.Contains(out, "color: green") {
		t.Fatalf("expected green style, got: %s", out)
	}
}

func TestRejectsSymlinkEscapingAllowedDir(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix symlink test")
	}
	root := t.TempDir()
	allowed := filepath.Join(root, "allowed")
	if err := os.MkdirAll(allowed, 0o755); err != nil {
		t.Fatalf("mkdir allowed: %v", err)
	}
	secret := filepath.Join(root, "secret.css")
	if err := os.WriteFile(secret, []byte("p { color: red; }"), 0o600); err != nil {
		t.Fatalf("write secret: %v", err)
	}
	escapeLink := filepath.Join(allowed, "escape.css")
	if err := os.Symlink(secret, escapeLink); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	inliner, err := mailcssinliner.New(mailcssinliner.WithAllowedLinkDir(allowed))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer func() { _ = inliner.Close() }()

	_, err = inliner.Inline(`<html><head><link rel="stylesheet" href="escape.css"></head><body><p>Hi</p></body></html>`)
	if !errors.Is(err, mailcssinliner.ErrDisallowedStylesheetPath) {
		t.Fatalf("escaping symlink: expected ErrDisallowedStylesheetPath, got %v", err)
	}
}

func TestRejectsRemoteAndSchemeStylesheetsByDefault(t *testing.T) {
	inliner, err := mailcssinliner.New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	remoteHrefs := []string{
		"https://user:secret@cdn.example.test/mail.css?token=private#frag",
		"http://169.254.169.254/latest/meta-data/",
		"//cdn.example.test/mail.css",
		"file:///etc/passwd",
		"data:text/css,p{color:red}",
		"ftp://files.example.test/mail.css",
	}
	for _, href := range remoteHrefs {
		html := fmt.Sprintf(`<html><head><link rel="stylesheet" href=%q></head><body><p>Hi</p></body></html>`, href)
		_, err := inliner.Inline(html)
		if !errors.Is(err, mailcssinliner.ErrRemoteStylesheetDisabled) {
			t.Fatalf("href %q: expected ErrRemoteStylesheetDisabled, got %v", href, err)
		}
		if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "private") || strings.Contains(err.Error(), "frag") {
			t.Fatalf("error leaked credentials/query/fragment: %v", err)
		}
	}
}

func TestLinkPolicyIgnorePreservesLinksWithoutReading(t *testing.T) {
	inliner, err := mailcssinliner.New(
		mailcssinliner.WithLinkPolicy(mailcssinliner.LinkPolicyIgnore),
		mailcssinliner.WithCSS("p { color: #222; }"),
	)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	html := `<html><head><link rel="stylesheet" href="https://example.test/remote.css"></head><body><p>Hi</p></body></html>`
	out, err := inliner.Inline(html)
	if err != nil {
		t.Fatalf("Inline with LinkPolicyIgnore failed: %v", err)
	}
	if !strings.Contains(out, `href="https://example.test/remote.css"`) {
		t.Fatalf("expected link tag to be preserved: %s", out)
	}
	if !strings.Contains(out, "color: #222") {
		t.Fatalf("expected configured CSS to still inline: %s", out)
	}
}

func TestRejectsCSSPropertyNameAttributeInjectionAcrossAllSources(t *testing.T) {
	payloads := []struct {
		name string
		css  string
	}{
		{"escaped-quote-onclick", `p { \22\20 onclick\3d alert\28 1\29\20 x\22 : 1; }`},
		{"escaped-double-quote", `p { color\22 : red; }`},
		{"escaped-6digit-quote", `p { color\000022 : red; }`},
		{"escaped-ampersand", `p { color\26 : red; }`},
		{"escaped-lt", `p { color\3c : red; }`},
		{"escaped-upper-lt", `p { color\3C : red; }`},
		{"escaped-gt", `p { color\3e : red; }`},
		{"escaped-backslash", `p { color\5c : red; }`},
		{"escaped-nul", `p { color\0 : red; }`},
		{"literal-backslash-quote", `p { color\" : red; }`},
		{"nested-media-escape", `@media screen { p { \22 onclick=1: 2; } }`},
		{"nested-font-face-escape", `@font-face { \22 src: url(x); }`},
	}

	inliner, err := mailcssinliner.New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	for _, tc := range payloads {
		t.Run("style-tag/"+tc.name, func(t *testing.T) {
			html := fmt.Sprintf(`<html><head><style>%s</style></head><body><p>Hi</p></body></html>`, tc.css)
			_, err := inliner.Inline(html)
			if !errors.Is(err, mailcssinliner.ErrUnsafeCSSPropertyName) {
				t.Fatalf("expected ErrUnsafeCSSPropertyName, got %v", err)
			}
		})

		t.Run("svg-style-tag/"+tc.name, func(t *testing.T) {
			html := fmt.Sprintf(`<html><body><svg><style>%s</style></svg><p>Hi</p></body></html>`, tc.css)
			_, err := inliner.Inline(html)
			if !errors.Is(err, mailcssinliner.ErrUnsafeCSSPropertyName) {
				t.Fatalf("expected ErrUnsafeCSSPropertyName for SVG <style>, got %v", err)
			}
		})

		t.Run("configured-css/"+tc.name, func(t *testing.T) {
			_, err := mailcssinliner.New(mailcssinliner.WithCSS(tc.css))
			if !errors.Is(err, mailcssinliner.ErrUnsafeCSSPropertyName) {
				t.Fatalf("expected ErrUnsafeCSSPropertyName on New(WithCSS), got %v", err)
			}
		})

		t.Run("extra-css/"+tc.name, func(t *testing.T) {
			_, err := inliner.InlineWithCSS(`<html><body><p>Hi</p></body></html>`, tc.css)
			if !errors.Is(err, mailcssinliner.ErrUnsafeCSSPropertyName) {
				t.Fatalf("expected ErrUnsafeCSSPropertyName on InlineWithCSS, got %v", err)
			}
		})
	}

	// Existing inline style attribute with escaped quote must also fail closed.
	_, err = inliner.Inline(`<html><body><p style='\22\20 onclick\3d alert\28 1\29\20 x\22 : 1'>Hi</p></body></html>`)
	if !errors.Is(err, mailcssinliner.ErrUnsafeCSSPropertyName) {
		t.Fatalf("inline style attribute: expected ErrUnsafeCSSPropertyName, got %v", err)
	}

	// Safe CSS escape decoding to an ordinary ASCII property name is normalized and allowed.
	out, err := inliner.Inline(`<html><head><style>p { col\6fr: green; }</style></head><body><p>Hi</p></body></html>`)
	if err != nil {
		t.Fatalf("safe CSS escape in property name should succeed, got %v", err)
	}
	if !strings.Contains(out, "color: green") {
		t.Fatalf("expected decoded property name color: green, got: %s", out)
	}

	// Linked stylesheet with escaped quote must also fail closed.
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "evil.css"), []byte(`p { \22 onclick=1: red; }`), 0o600); err != nil {
		t.Fatalf("write evil.css: %v", err)
	}
	linkInliner, err := mailcssinliner.New(mailcssinliner.WithAllowedLinkDir(dir))
	if err != nil {
		t.Fatalf("New with dir: %v", err)
	}
	defer func() { _ = linkInliner.Close() }()
	_, err = linkInliner.Inline(`<html><head><link rel="stylesheet" href="evil.css"></head><body><p>Hi</p></body></html>`)
	if !errors.Is(err, mailcssinliner.ErrUnsafeCSSPropertyName) {
		t.Fatalf("linked css: expected ErrUnsafeCSSPropertyName, got %v", err)
	}
}

func TestIgnoresLinkTagsInsideCommentsAndRawElements(t *testing.T) {
	inliner, err := mailcssinliner.New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	html := `<!DOCTYPE html><html><head>
		<!-- <link rel="stylesheet" href="https://example.test/comment.css"> -->
		<!--><link rel="icon" href="https://example.test/icon.ico">
		<!--->
		<!-- test --!>
	</head><body>
		<textarea><link rel="stylesheet" href="https://example.test/textarea.css"></textarea>
		<style>/* <link rel="stylesheet" href="https://example.test/style.css"> */ p { color: #333; }</style>
		<p>Hello</p>
	</body></html>`
	out, err := inliner.Inline(html)
	if err != nil {
		t.Fatalf("Inline failed: %v", err)
	}
	if !strings.Contains(out, "color: #333") {
		t.Fatalf("expected p style to inline: %s", out)
	}
}

func TestEnforcesResourceBounds(t *testing.T) {
	t.Run("MaxHTMLBytes", func(t *testing.T) {
		inliner, err := mailcssinliner.New(mailcssinliner.WithMaxHTMLBytes(16))
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		_, err = inliner.Inline("<html><body><p>too long html</p></body></html>")
		if !errors.Is(err, mailcssinliner.ErrHTMLTooLarge) {
			t.Fatalf("expected ErrHTMLTooLarge, got %v", err)
		}
	})

	t.Run("MaxCSSBytes-including-separator", func(t *testing.T) {
		a := "p{color:red}"  // 12 bytes
		b := "a{color:blue}" // 13 bytes; combined with '\n' = 26 bytes
		inliner, err := mailcssinliner.New(
			mailcssinliner.WithCSS(a),
			mailcssinliner.WithMaxCSSBytes(25),
		)
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		_, err = inliner.InlineWithCSS("<html><body><p>Hi</p></body></html>", b)
		if !errors.Is(err, mailcssinliner.ErrCSSTooLarge) {
			t.Fatalf("expected ErrCSSTooLarge at separator boundary, got %v", err)
		}

		// Exact boundary (26 bytes) succeeds, and empty extra CSS at exact boundary succeeds.
		inlinerExact, err := mailcssinliner.New(
			mailcssinliner.WithCSS(a),
			mailcssinliner.WithMaxCSSBytes(26),
		)
		if err != nil {
			t.Fatalf("New exact: %v", err)
		}
		if _, err := inlinerExact.InlineWithCSS("<html><body><p>Hi</p></body></html>", b); err != nil {
			t.Fatalf("exact boundary failed: %v", err)
		}
	})

	t.Run("CustomLoaderCannotBypassMaxCSSBytes", func(t *testing.T) {
		loader := mailcssinliner.StylesheetLoaderFunc(func(href string, _ int) (string, error) {
			return strings.Repeat("a", 100), nil
		})
		inliner, err := mailcssinliner.New(
			mailcssinliner.WithStylesheetLoader(loader),
			mailcssinliner.WithMaxCSSBytes(32),
		)
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		_, err = inliner.Inline(`<html><head><link rel="stylesheet" href="big.css"></head><body><p>Hi</p></body></html>`)
		if !errors.Is(err, mailcssinliner.ErrCSSTooLarge) {
			t.Fatalf("expected ErrCSSTooLarge, got %v", err)
		}
	})

	t.Run("MaxLinkTags", func(t *testing.T) {
		inliner, err := mailcssinliner.New(mailcssinliner.WithMaxLinkTags(1))
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		_, err = inliner.Inline(`<html><head><link rel="stylesheet" href="a.css"><link rel="stylesheet" href="b.css"></head><body></body></html>`)
		if !errors.Is(err, mailcssinliner.ErrTooManyStylesheetLinks) {
			t.Fatalf("expected ErrTooManyStylesheetLinks, got %v", err)
		}
	})

	t.Run("MaxElements", func(t *testing.T) {
		inliner, err := mailcssinliner.New(mailcssinliner.WithMaxElements(5))
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		_, err = inliner.Inline("<html><body><p>1</p><p>2</p><p>3</p><p>4</p></body></html>")
		if !errors.Is(err, mailcssinliner.ErrTooManyHTMLElements) {
			t.Fatalf("expected ErrTooManyHTMLElements, got %v", err)
		}
	})

	t.Run("MaxAttributesPerTag", func(t *testing.T) {
		inliner, err := mailcssinliner.New(mailcssinliner.WithMaxAttributesPerTag(3))
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		_, err = inliner.Inline(`<html><body><div a="1" b="2" c="3" d="4"></div></body></html>`)
		if !errors.Is(err, mailcssinliner.ErrTooManyTagAttributes) {
			t.Fatalf("expected ErrTooManyTagAttributes, got %v", err)
		}
	})

	t.Run("MaxNestingDepth", func(t *testing.T) {
		inliner, err := mailcssinliner.New(mailcssinliner.WithMaxNestingDepth(4))
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		_, err = inliner.Inline("<html><body><div><div><div><p>deep</p></div></div></div></body></html>")
		if !errors.Is(err, mailcssinliner.ErrHTMLNestingTooDeep) {
			t.Fatalf("expected ErrHTMLNestingTooDeep, got %v", err)
		}
	})

	t.Run("MaxCSSRules", func(t *testing.T) {
		inliner, err := mailcssinliner.New(mailcssinliner.WithMaxCSSRules(2))
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		_, err = inliner.Inline(`<html><head><style>h1, h2, h3 { color: red; }</style></head><body><h1>Hi</h1></body></html>`)
		if !errors.Is(err, mailcssinliner.ErrTooManyCSSRules) {
			t.Fatalf("expected ErrTooManyCSSRules, got %v", err)
		}
	})

	t.Run("MaxCSSDeclarations", func(t *testing.T) {
		inliner, err := mailcssinliner.New(mailcssinliner.WithMaxCSSDeclarations(2))
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		_, err = inliner.Inline(`<html><head><style>p { color: red; margin: 0; padding: 0; }</style></head><body><p>Hi</p></body></html>`)
		if !errors.Is(err, mailcssinliner.ErrTooManyCSSDeclarations) {
			t.Fatalf("expected ErrTooManyCSSDeclarations, got %v", err)
		}
	})

	t.Run("MaxOutputBytes", func(t *testing.T) {
		inliner, err := mailcssinliner.New(
			mailcssinliner.WithCSS("p { color: #112233; background-color: #ffffff; padding: 12px; }"),
			mailcssinliner.WithMaxOutputBytes(64),
		)
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		_, err = inliner.Inline("<html><body><p>a</p><p>b</p></body></html>")
		if !errors.Is(err, mailcssinliner.ErrOutputTooLarge) {
			t.Fatalf("expected ErrOutputTooLarge, got %v", err)
		}
	})
}

func TestRejectsDirectoryAsCSSFile(t *testing.T) {
	dir := t.TempDir()
	_, err := mailcssinliner.New(mailcssinliner.WithCSSFile(dir))
	if !errors.Is(err, mailcssinliner.ErrInvalidConfigPath) {
		t.Fatalf("directory as CSS file: expected ErrInvalidConfigPath, got %v", err)
	}
}

func TestDuplicateInlineStyleAttributesValidatedAndCanonicalized(t *testing.T) {
	inliner, err := mailcssinliner.New(mailcssinliner.WithCSS("p { font-size: 14px; }"))
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	// Malicious escape in the winning first style attribute must fail closed.
	_, err = inliner.Inline(`<html><body><p style='\22 onclick=alert(1): 1' style="color: green">Hi</p></body></html>`)
	if !errors.Is(err, mailcssinliner.ErrUnsafeCSSPropertyName) {
		t.Fatalf("first duplicate inline style with escape: expected ErrUnsafeCSSPropertyName, got %v", err)
	}

	// Duplicate second style attribute is discarded by HTML5 tokenization and
	// never survives into the serialized output.
	out, err := inliner.Inline(`<html><body><p style="color: green" style='\22 onclick=alert(1): 1'>Hi</p></body></html>`)
	if err != nil {
		t.Fatalf("discarded second duplicate style failed unexpectedly: %v", err)
	}
	if strings.Count(out, `style="`) != 1 || strings.Contains(out, "onclick") || strings.Contains(out, `\22`) {
		t.Fatalf("duplicate second style leaked into output: %s", out)
	}
	if !strings.Contains(out, "color: green") || !strings.Contains(out, "font-size: 14px") {
		t.Fatalf("expected first style merged with stylesheet rule, got: %s", out)
	}

	// Benign duplicate style attributes canonicalize to a single validated style attribute.
	out2, err := inliner.Inline(`<html><body><p style="color: green" style="color: red">Hi</p></body></html>`)
	if err != nil {
		t.Fatalf("benign duplicate style failed: %v", err)
	}
	if strings.Count(out2, `style="`) != 1 {
		t.Fatalf("expected exactly one style attribute in output, got: %s", out2)
	}
	if !strings.Contains(out2, "color: green") || !strings.Contains(out2, "font-size: 14px") {
		t.Fatalf("expected first style merged with stylesheet rule, got: %s", out2)
	}
}

func TestErrorMessagesRedactFullPathsAndLoaderCredentials(t *testing.T) {
	parent := t.TempDir()
	secretDir := filepath.Join(parent, "super-secret-tenant-path")
	missing := filepath.Join(secretDir, "mail.css")

	_, err := mailcssinliner.New(mailcssinliner.WithCSSFile(missing))
	if !errors.Is(err, mailcssinliner.ErrInvalidConfigPath) {
		t.Fatalf("expected ErrInvalidConfigPath, got %v", err)
	}
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected underlying os.ErrNotExist to remain accessible via Unwrap, got %v", err)
	}
	if strings.Contains(err.Error(), "super-secret-tenant-path") {
		t.Fatalf("Error.Error() leaked full filesystem path: %v", err)
	}

	// Custom loader errors must never leak raw URLs, credentials, or tokens
	// through Error.Error(), even when wrapping recognized sentinel errors.
	cases := []struct {
		name      string
		loaderErr error
		wantKind  error
	}{
		{
			name:      "arbitrary-cause",
			loaderErr: errors.New("GET https://alice:topsecret@internal.example.test/a.css?token=private-tok: 500"),
			wantKind:  mailcssinliner.ErrLoader,
		},
		{
			name:      "wrapped-disallowed",
			loaderErr: fmt.Errorf("%w: https://alice:topsecret@internal.example.test/a.css?token=private-tok", mailcssinliner.ErrDisallowedStylesheetPath),
			wantKind:  mailcssinliner.ErrDisallowedStylesheetPath,
		},
		{
			name:      "wrapped-remote",
			loaderErr: fmt.Errorf("%w: https://alice:topsecret@internal.example.test/a.css?token=private-tok", mailcssinliner.ErrRemoteStylesheetDisabled),
			wantKind:  mailcssinliner.ErrRemoteStylesheetDisabled,
		},
		{
			name:      "wrapped-css-too-large",
			loaderErr: fmt.Errorf("%w: https://alice:topsecret@internal.example.test/a.css?token=private-tok", mailcssinliner.ErrCSSTooLarge),
			wantKind:  mailcssinliner.ErrCSSTooLarge,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			inliner, err := mailcssinliner.New(
				mailcssinliner.WithStylesheetLoader(mailcssinliner.StylesheetLoaderFunc(func(string, int) (string, error) {
					return "", tc.loaderErr
				})),
			)
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			_, err = inliner.Inline(`<html><head><link rel="stylesheet" href="https://alice:topsecret@internal.example.test/a.css?token=private-tok"></head><body><p>Hi</p></body></html>`)
			if !errors.Is(err, tc.wantKind) {
				t.Fatalf("expected %v, got %v", tc.wantKind, err)
			}
			if !errors.Is(err, tc.loaderErr) {
				t.Fatalf("expected underlying loader error accessible via Unwrap")
			}
			msg := err.Error()
			if strings.Contains(msg, "topsecret") || strings.Contains(msg, "private-tok") {
				t.Fatalf("Error.Error() leaked sensitive loader detail: %q", msg)
			}
		})
	}
}

func TestSelectorMultiplierAndComplexityAndPreTransformExpansionBounds(t *testing.T) {
	t.Run("selector-declaration-multiplier", func(t *testing.T) {
		// 3 selectors * 2 declarations = 6 selector-declaration pairs > limit 4.
		inliner, err := mailcssinliner.New(mailcssinliner.WithMaxCSSDeclarations(4))
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		_, err = inliner.Inline(`<html><head><style>h1, h2, h3 { color: red; margin: 0; }</style></head><body><h1>Hi</h1></body></html>`)
		if !errors.Is(err, mailcssinliner.ErrTooManyCSSDeclarations) {
			t.Fatalf("expected ErrTooManyCSSDeclarations for selector*declaration multiplier, got %v", err)
		}
	})

	t.Run("selector-complexity-limit", func(t *testing.T) {
		inliner, err := mailcssinliner.New()
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		deepSel := strings.Repeat("div > ", 30) + "p"
		_, err = inliner.Inline(`<html><head><style>` + deepSel + ` { color: red; }</style></head><body><p>Hi</p></body></html>`)
		if !errors.Is(err, mailcssinliner.ErrInline) {
			t.Fatalf("expected ErrInline for overly complex selector, got %v", err)
		}
	})

	t.Run("pre-transform-output-expansion-bound", func(t *testing.T) {
		inliner, err := mailcssinliner.New(
			mailcssinliner.WithMaxOutputBytes(4096),
			mailcssinliner.WithCSS("p { background-image: url('"+strings.Repeat("a", 500)+"'); }"),
		)
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		html := "<html><body>" + strings.Repeat("<p>x</p>", 50) + "</body></html>"
		_, err = inliner.Inline(html)
		if !errors.Is(err, mailcssinliner.ErrOutputTooLarge) {
			t.Fatalf("expected ErrOutputTooLarge on large style expansion, got %v", err)
		}
	})

	t.Run("custom-loader-closing-inliner-does-not-deadlock", func(t *testing.T) {
		var inliner *mailcssinliner.Inliner
		var err error
		inliner, err = mailcssinliner.New(
			mailcssinliner.WithStylesheetLoader(mailcssinliner.StylesheetLoaderFunc(func(string, int) (string, error) {
				_ = inliner.Close()
				return "p { color: green; }", nil
			})),
		)
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		out, err := inliner.Inline(`<html><head><link rel="stylesheet" href="virtual.css"></head><body><p>Hi</p></body></html>`)
		if err != nil {
			t.Fatalf("Inline: %v", err)
		}
		if !strings.Contains(out, "color: green") {
			t.Fatalf("expected style applied: %s", out)
		}
	})

	t.Run("rejects-selector-targeting-internal-marker", func(t *testing.T) {
		inliner, err := mailcssinliner.New()
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		_, err = inliner.Inline(`<html><head><style>[PR-EL-ID] { color: red; }</style></head><body><p>Hi</p></body></html>`)
		if !errors.Is(err, mailcssinliner.ErrInline) {
			t.Fatalf("expected ErrInline for reserved marker selector, got %v", err)
		}
	})

	t.Run("protocol-relative-href-with-scheme-in-path-redacts-userinfo", func(t *testing.T) {
		inliner, err := mailcssinliner.New()
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		_, err = inliner.Inline(`<html><head><link rel="stylesheet" href="//alice:topsecret@cdn.example.test/proxy://foo/mail.css?tok=private"></head><body><p>Hi</p></body></html>`)
		if !errors.Is(err, mailcssinliner.ErrRemoteStylesheetDisabled) {
			t.Fatalf("expected ErrRemoteStylesheetDisabled, got %v", err)
		}
		msg := err.Error()
		for _, secret := range []string{"alice", "topsecret", "private"} {
			if strings.Contains(msg, secret) {
				t.Fatalf("error message leaked %q: %s", secret, msg)
			}
		}
	})

	t.Run("mixed-case-property-names-canonicalized", func(t *testing.T) {
		inliner, err := mailcssinliner.New(mailcssinliner.WithMaxOutputBytes(200))
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		out, err := inliner.Inline(`<html><head><style>p { COLOR: red; color: blue; }</style></head><body><p>Hi</p></body></html>`)
		if err != nil {
			t.Fatalf("Inline: %v", err)
		}
		if !strings.Contains(out, "color: blue") {
			t.Fatalf("expected canonicalized lowercase color: blue, got: %s", out)
		}
	})
}

func TestPreservesPreexistingMarkerAttribute(t *testing.T) {
	inliner, err := mailcssinliner.New(mailcssinliner.WithCSS("p { color: #111111; }"))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	out, err := inliner.Inline(`<!DOCTYPE html><html><body><p pr-el-id="custom">Hi</p></body></html>`)
	if err != nil {
		t.Fatalf("Inline failed: %v", err)
	}
	if !strings.Contains(out, `pr-el-id="custom"`) || !strings.Contains(out, `color: #111111`) {
		t.Fatalf("expected attribute and style to be preserved: %s", out)
	}
}

func TestNegativeOptionsRejected(t *testing.T) {
	_, err := mailcssinliner.New(mailcssinliner.WithMaxHTMLBytes(-1))
	if !errors.Is(err, mailcssinliner.ErrInvalidOption) {
		t.Fatalf("expected ErrInvalidOption, got %v", err)
	}
	_, err = mailcssinliner.New(mailcssinliner.WithLinkPolicy(mailcssinliner.LinkPolicy(99)))
	if !errors.Is(err, mailcssinliner.ErrInvalidOption) {
		t.Fatalf("expected ErrInvalidOption for unknown LinkPolicy, got %v", err)
	}
}
