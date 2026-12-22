# laravel-go-mail-css-inliner

<!-- kit:badges -->
[![CI](https://img.shields.io/github/actions/workflow/status/bowerbird-si/laravel-go-mail-css-inliner/ci.yml?branch=main&style=flat&logo=githubactions&logoColor=white&label=CI)](https://github.com/bowerbird-si/laravel-go-mail-css-inliner/actions/workflows/ci.yml) [![status: alpha](https://img.shields.io/badge/status-alpha-orange?style=flat)](#status-and-licence) [![Go reference](https://img.shields.io/badge/pkg.go.dev-reference-blue?style=flat&logo=go)](https://pkg.go.dev/github.com/bowerbird-si/laravel-go-mail-css-inliner) [![docs](https://img.shields.io/badge/docs-guide-blue?style=flat&logo=readthedocs)](https://oss.bowerbird.si/go-mail-css-inliner/) [![PHP parity: full](https://img.shields.io/badge/parity-full%20%C2%B7%2041%20fixtures-brightgreen?style=flat&logo=php)](#php-parity) [![Go 1.27](https://img.shields.io/badge/Go-1.27-blue?style=flat&logo=go)](#compatibility) [![Licence: MIT](https://img.shields.io/badge/licence-MIT-blue?style=flat)](LICENSE) [![Discord](https://img.shields.io/badge/community-Discord-5865F2?style=flat&logo=discord)](https://bowerbird.si/community)
<!-- /kit:badges -->

Go port of [`fedeisas/laravel-mail-css-inliner`](https://github.com/fedeisas/laravel-mail-css-inliner): inline CSS from style blocks and stylesheets into HTML emails for Laravel for Go.

It turns rules from `<style>` blocks, configured CSS files, and opt-in allowlisted `<link rel="stylesheet">` tags into inline `style` attributes while keeping `<style>` blocks and `@media` queries intact. Use `laravelmailcssinliner` with Laravel for Go v0.5.0, or import the framework-free root `mailcssinliner` package directly without a framework.

## Quick start

```shellscript
go get github.com/bowerbird-si/laravel-go-mail-css-inliner
```

Inline an HTML email with the framework-free root package ([`example_test.go`](example_test.go)):

```go
package mailcssinliner_test

import (
	"fmt"
	"strings"

	"github.com/bowerbird-si/laravel-go-mail-css-inliner"
)

func Example() {
	inliner, err := mailcssinliner.New(
		mailcssinliner.WithCSS(".cta { background-color: #1d4ed8; color: #ffffff; padding: 12px 20px; }"),
	)
	if err != nil {
		panic(err)
	}
	defer func() { _ = inliner.Close() }()

	html := `<!DOCTYPE html>
<html>
<head>
  <style>
    h1 { font-size: 24px; color: #111111; }
    @media (max-width: 600px) { .cta { display: block; } }
  </style>
</head>
<body>
  <h1>Welcome</h1>
  <a class="cta" href="https://example.test/start">Get started</a>
</body>
</html>`

	inlined, err := inliner.Inline(html)
	if err != nil {
		panic(err)
	}

	fmt.Println(strings.Contains(inlined, `style="font-size: 24px; color: #111111;"`))
	fmt.Println(strings.Contains(inlined, `background-color: #1d4ed8`))
	fmt.Println(strings.Contains(inlined, `@media (max-width: 600px)`))
	// Output:
	// true
	// true
	// true
}
```

Register the adapter in a Laravel for Go v0.5.0 application ([`laravelmailcssinliner/example_test.go`](laravelmailcssinliner/example_test.go)):

```go
package laravelmailcssinliner_test

import (
	"context"
	"fmt"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/mail"

	"github.com/bowerbird-si/laravel-go-mail-css-inliner/laravelmailcssinliner"
)

func ExampleNew() {
	app, err := laravel.New(laravel.Options{
		Env: config.NewEnv(map[string]string{
			"APP_ENV":           "testing",
			"APP_KEY":           "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
			"MAIL_MAILER":       "log",
			"MAIL_FROM_ADDRESS": "sender@example.test",
		}),
		Packages: []laravel.Package{
			laravelmailcssinliner.New(func(cfg *laravelmailcssinliner.Config) {
				cfg.CSS = append(cfg.CSS, ".cta { color: #ffffff; background-color: #1d4ed8; }")
			}),
		},
	})
	if err != nil {
		panic(err)
	}
	defer func() { _ = app.Close() }()

	ctx := app.Context(context.Background())
	email, err := laravelmailcssinliner.To(mail.Addr("recipient@example.test")).Render(ctx, mail.Message{
		Subject: "Welcome",
		HTML:    `<!DOCTYPE html><html><head><style>h1 { color: #111111; }</style></head><body><h1>Hello</h1><a class="cta">Go</a></body></html>`,
		Text:    "Hello",
	})
	if err != nil {
		panic(err)
	}

	fmt.Println(strings.Contains(email.HTML, `style="color: #111111;"`))
	fmt.Println(strings.Contains(email.HTML, `background-color: #1d4ed8`))
	fmt.Println(email.Text)
	// Output:
	// true
	// true
	// Hello
}
```

CI compiles and runs both examples.

## PHP parity

<!-- kit:parity -->
Follows [fedeisas/laravel-mail-css-inliner](https://github.com/fedeisas/laravel-mail-css-inliner) 6.0.0 (commit `5282b0ea8a44`).

| Parity level | Abilities | Covered | Diverged | Planned | PHP fixtures | Last verified |
| --- | --- | --- | --- | --- | --- | --- |
| full | 38 | 25 | 13 | 0 | 41 | 2026-12-12 |

Every ability is listed in [`parity.toml`](https://github.com/bowerbird-si/laravel-go-mail-css-inliner/blob/main/parity.toml), with the tests that cover it or the reason it differs.
<!-- /kit:parity -->

## Differences from PHP

Every deliberate difference recorded as `diverged` in [`parity.toml`](parity.toml):

- **Local `<link rel="stylesheet">` path restriction (`inliner.link_path_restriction`):** Local `<link>` paths resolve only inside explicitly configured allowed directories (`AllowedLinkDirs`, empty by default, held via `os.Root`). Traversal (`..`), absolute paths, backslashes, NUL bytes, and symlinks leaving configured roots are rejected.
- **Remote `<link rel="stylesheet">` fetching (`inliner.link_remote_stylesheet`):** Remote stylesheet fetching (`http://`, `https://`, `//`, `file:`, `data:`, and other URI schemes) is disabled by default so inlining makes no outbound network requests. Supply a custom `StylesheetLoader` or pre-load CSS via configured files when external styles are needed.
- **Cross-source CSS precedence (`inliner.css_precedence`):** Applies source order strictly across stylesheets (`<style>` blocks, then configured CSS files, then `<link rel="stylesheet">` files, then extra CSS, then inline `style`), so equal-specificity rules in configured or linked CSS always override earlier `<style>` blocks even when a `<style>` block defines multiple rules; PHP's `css-to-inline-styles` resets rule order indices per CSS source.
- **Empty HTML input (`inliner.empty_html`):** Empty HTML input returns an empty string without error instead of throwing PHP 8's `DOMDocument::loadHTML()` `ValueError`.
- **HTML5 serialization (`inliner.html_serialization`):** Uses `golang.org/x/net/html` HTML5 serialization rather than libxml2 HTML4 serialization (doctype, attribute ordering, quote escaping, and declaration whitespace may differ while inlined CSS declarations match).
- **Custom converter (`inliner.custom_converter`):** PHP accepts a replacement `CssToInlineStyles` instance; Go configures functional options and custom `StylesheetLoader` implementations via `mailcssinliner.New(...)` rather than swapping the CSS engine.
- **`data-css-inline="ignore"` (`inliner.ignore_attribute`):** PHP inlines every `<style>` block regardless of `data-css-inline` attributes; this port honors `data-css-inline="ignore"` to skip marked `<style>` blocks, stylesheet `<link>` tags, and elements.
- **Empty-body emails (`mail.empty_body`):** PHP's Symfony Mailer `Email::getBody()` throws `LogicException` when a message has no text, HTML, or attachments; Laravel for Go allows empty-body messages (such as provider templates) and passes them through unchanged without invoking the CSS inliner.
- **UTF-8 mail bodies (`mail.charset_preserved`):** Laravel for Go represents email HTML and plain-text bodies as UTF-8 strings rather than arbitrary MIME text-part charsets.
- **Explicit package registration (`laravel.provider_autodiscovery`):** PHP auto-discovers the service provider via Composer; Laravel for Go registers `laravelmailcssinliner.New()` explicitly in `laravel.Options.Packages`.
- **Typed configuration (`laravel.config_publish`):** Laravel for Go configures packages through typed `Config` structs, environment variables, and `laravelmailcssinliner.New(...)` callbacks instead of published PHP config files.
- **Explicit mail helpers (`laravel.event.message_sending`):** `go.laravel.com` v0.5.0 does not expose a pre-send mail event or built-in transport hook, so the adapter offers explicit `PendingMailer` helpers (`To`, `Use`, `Send`, `Queue`, `Render`), `InlineEmail`, `InlineMessage`, and `WrapTransport`.
- **No Symfony Mailer events (`laravel.event.symfony_message`):** Laravel for Go uses `go.laravel.com/mail` rather than Symfony Mailer.

## Installation and configuration

Install the module:

```shellscript
go get github.com/bowerbird-si/laravel-go-mail-css-inliner
```

Register `laravelmailcssinliner.New()` in `laravel.Options.Packages`, configure shared stylesheets via
`MAIL_CSS_INLINER_CSS_FILES` or `cfg.CSSFiles`, and deliver emails with
`laravelmailcssinliner.To(recipient).Send(ctx, mailable)` or `.Queue(ctx, mailable)`.

See the [documentation](docs/index.md) for [Getting started](docs/getting-started.md),
[Configuration](docs/configuration.md), [Cookbook](docs/cookbook.md), [Testing](docs/testing.md),
[Migrating from PHP](docs/migrating-from-php.md), [Troubleshooting](docs/troubleshooting.md), and
[Security](docs/security.md).

## Compatibility

<!-- kit:compatibility -->
| Module | Framework | Lowest supported | Latest tested | Go |
| --- | --- | --- | --- | --- |
| `github.com/bowerbird-si/laravel-go-mail-css-inliner` | `go.laravel.com` v0.5.0 | v0.5.0 | v0.5.0 | 1.27 |
<!-- /kit:compatibility -->

<!-- kit:counts -->
49 tests · 41 PHP fixtures · 2 fuzz targets (counted by `kit readme`)
<!-- /kit:counts -->

<!-- kit:related -->
## Related packages

- [`laravel-rust-mail-css-inliner`](https://github.com/bowerbird-si/laravel-rust-mail-css-inliner): the Rust version of this package.
<!-- /kit:related -->

## Contributing

Issues and pull requests are welcome, of any size: bug reports, failing test cases, docs fixes, new
features. Contributions written with AI coding agents are welcome too; please say what you checked.
Run `scripts/kit ci` before opening a pull request, and see [CONTRIBUTING.md](CONTRIBUTING.md). If
you aren't sure, open an issue first.

## Credits

Based on [fedeisas/laravel-mail-css-inliner](https://github.com/fedeisas/laravel-mail-css-inliner).
Its licence notice is in [NOTICE](NOTICE).

## Status and licence

Maintenance status: active. MIT licensed, see [LICENSE](LICENSE).

Community package, not affiliated with Laravel.
