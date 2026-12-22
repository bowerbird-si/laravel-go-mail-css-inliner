# Getting started

Install `laravel-go-mail-css-inliner`, inline an HTML email with the core package, and wire the adapter into a Laravel for Go v0.5.0 application.

## Prerequisites

- Go 1.27 or newer.
- Laravel for Go (`go.laravel.com`) v0.5.0 when using the `laravelmailcssinliner` adapter package. The root `mailcssinliner` package has no framework dependency.

## Installation

Add the module to your project:

```shellscript
go get github.com/bowerbird-si/laravel-go-mail-css-inliner
```

## Inline your first email (core package)

Import the root `mailcssinliner` package to inline `<style>` blocks and configured CSS without a framework:

```go
package main

import (
	"fmt"
	"log"

	"github.com/bowerbird-si/laravel-go-mail-css-inliner"
)

func main() {
	inliner, err := mailcssinliner.New(
		mailcssinliner.WithCSS(".cta { background-color: #1d4ed8; color: #ffffff; padding: 12px 20px; }"),
	)
	if err != nil {
		log.Fatal(err)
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
		log.Fatal(err)
	}
	fmt.Println(inlined)
}
```

`<style>` blocks stay in the output so `@media` queries remain active in supporting email clients, while matching non-media rules are written into inline `style="..."` attributes.

## Register in Laravel for Go v0.5.0

Add `laravelmailcssinliner.New(...)` to `laravel.Options.Packages`:

```go
app, err := laravel.New(laravel.Options{
	Packages: []laravel.Package{
		laravelmailcssinliner.New(func(cfg *laravelmailcssinliner.Config) {
			cfg.CSSFiles = append(cfg.CSSFiles, "resources/css/mail.css")
		}),
	},
})
```

Then send, queue, or render any `mail.Mailable` through `laravelmailcssinliner`:

```go
func sendWelcome(ctx context.Context, recipient mail.Recipient) error {
	return laravelmailcssinliner.To(recipient).Send(ctx, mail.Message{
		Subject: "Welcome",
		HTML:    `<!DOCTYPE html><html><head><style>h1 { color: #111111; }</style></head><body><h1>Hello</h1></body></html>`,
		Text:    "Hello",
	})
}
```

Plain-text bodies, file attachments, inline CID images, headers, tags, and `mail.TransportOption` values are preserved unmodified.

## Next

- [Configuration](configuration.md) for environment variables, allowed link directories, and bounds.
- [Cookbook](cookbook.md) for view templates, local stylesheet links, transport wrapping, and custom loaders.
- [Migrating from PHP](migrating-from-php.md) if you are porting from `fedeisas/laravel-mail-css-inliner`.
