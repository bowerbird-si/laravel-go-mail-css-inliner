package laravelmailcssinliner_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mail"
	"go.laravel.com/mailtest"

	"github.com/bowerbird-si/laravel-go-mail-css-inliner"
	"github.com/bowerbird-si/laravel-go-mail-css-inliner/laravelmailcssinliner"
)

// TestDocsCookbookRecipes verifies the recipes shown in docs/cookbook.md and
// docs/testing.md compile and produce their documented output.
func TestDocsCookbookRecipes(t *testing.T) {
	t.Run("allowlisted-link-directory", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "brand.css"), []byte(".heading { color: #1e3a8a; }"), 0o600); err != nil {
			t.Fatalf("write brand.css: %v", err)
		}

		client := laraveltest.New(t, laravel.Options{
			Env: config.NewEnv(baseTestEnv()),
			Packages: []laravel.Package{
				laravelmailcssinliner.New(func(cfg *laravelmailcssinliner.Config) {
					cfg.AllowedLinkDirs = append(cfg.AllowedLinkDirs, dir)
				}),
			},
		})
		sent := mailtest.New(client)

		err := laravelmailcssinliner.To(mail.Addr("buyer@example.test")).Send(client.Context(), mail.Message{
			Subject: "Monthly summary",
			HTML: `<!DOCTYPE html><html><head>
				<link rel="stylesheet" href="brand.css">
				<link rel="icon" href="https://example.test/favicon.ico">
			</head><body><h1 class="heading">Monthly summary</h1></body></html>`,
		})
		if err != nil {
			t.Fatalf("Send: %v", err)
		}

		sent.AssertSent(func(_ mail.Message, email *mail.Email) bool {
			return strings.Contains(email.HTML, "color: #1e3a8a") &&
				!strings.Contains(email.HTML, `href="brand.css"`) &&
				strings.Contains(email.HTML, `rel="icon"`)
		})
	})

	t.Run("link-policy-ignore", func(t *testing.T) {
		inliner, err := mailcssinliner.New(
			mailcssinliner.WithLinkPolicy(mailcssinliner.LinkPolicyIgnore),
			mailcssinliner.WithCSS("p { color: #1f2937; }"),
		)
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		out, err := inliner.Inline(`<html><head><link rel="stylesheet" href="https://example.test/fonts.css"></head><body><p>Body</p></body></html>`)
		if err != nil {
			t.Fatalf("Inline: %v", err)
		}
		if !strings.Contains(out, "color: #1f2937") || !strings.Contains(out, `href="https://example.test/fonts.css"`) {
			t.Fatalf("unexpected LinkPolicyIgnore output: %s", out)
		}
	})
}
