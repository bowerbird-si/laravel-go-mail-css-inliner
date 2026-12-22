# Cookbook

End-to-end recipes for view-backed mailables, allowlisted stylesheet links, transport wrapping, and custom stylesheet loaders.

## Inline view-backed mailables and queue delivery

**Goal:** Render an HTML email view, apply a shared CSS file, and enqueue the inlined email for background delivery.

**Setup:** Register `laravelmailcssinliner.New(...)` with your shared CSS file and pass your template filesystem via `laravel.Options.Views`.

```go
package mails

import (
	"context"
	"time"

	"go.laravel.com/mail"

	"github.com/bowerbird-si/laravel-go-mail-css-inliner/laravelmailcssinliner"
)

type OrderShipped struct {
	OrderID int
}

func (m OrderShipped) Build(context.Context) mail.Message {
	return mail.Message{
		Subject: "Your order has shipped",
		View:    "mails.order-shipped",
		Data:    m,
	}
}

func QueueOrderShipped(ctx context.Context, recipient mail.Recipient, orderID int) error {
	return laravelmailcssinliner.To(recipient).
		OnQueue("emails").
		Delay(10 * time.Second).
		Queue(ctx, OrderShipped{OrderID: orderID})
}
```

**How it works and pitfalls:** `PendingMailer.Queue` renders the HTML view and plain-text alternative through Laravel's mailer, inlines CSS into `email.HTML` only, and hands the inlined `*mail.Email` to `Mailer.QueueEmail`. If `OrderShipped` returns a view error or the CSS inliner rejects an unsafe property name or oversized body, `Queue` returns that error before anything is enqueued.

## Resolve allowlisted local `<link rel="stylesheet">` tags

**Goal:** Allow templates to reference local email stylesheets with `<link rel="stylesheet" href="brand.css">` without exposing files outside a dedicated directory.

**Setup:** Add a narrow directory containing only email CSS assets to `AllowedLinkDirs`.

```go
pkg := laravelmailcssinliner.New(func(cfg *laravelmailcssinliner.Config) {
	cfg.AllowedLinkDirs = append(cfg.AllowedLinkDirs, "resources/css/mail")
})
```

Template HTML:

```html
<!DOCTYPE html>
<html>
<head>
  <link rel="stylesheet" href="brand.css">
  <link rel="icon" href="https://example.test/favicon.ico">
</head>
<body>
  <h1 class="heading">Monthly summary</h1>
</body>
</html>
```

**How it works and pitfalls:** Exact lowercase `<link rel="stylesheet">` tags resolve relative to the held `os.Root` handle for `resources/css/mail` and are stripped from the output HTML after inlining. Non-stylesheet `<link>` tags (such as `rel="icon"` or `itemprop="target"`) remain untouched. Any absolute path, `..` traversal, or symlink pointing outside `resources/css/mail` returns `mailcssinliner.ErrDisallowedStylesheetPath`.

## Wrap a custom `mail.Transport` for automatic inlining

**Goal:** Inline CSS automatically for every email delivered through a custom named mailer without calling `laravelmailcssinliner.To(...)` at each send site.

**Setup:** Build a `*laravelmailcssinliner.Service` and wrap your transport with `Service.WrapTransport`, then register the wrapped transport in `laravel.Options.Mailers`.

```go
svc, err := laravelmailcssinliner.NewService(laravelmailcssinliner.DefaultConfig())
if err != nil {
	return err
}
inlinedTransport, err := svc.WrapTransport(innerTransport)
if err != nil {
	return err
}

app, err := laravel.New(laravel.Options{
	Mailers: map[string]mail.Transport{
		"inlined": inlinedTransport,
	},
})
```

**How it works and pitfalls:** `Transport.Send` clones `*mail.Email` before inlining `HTML`, so the caller's pointer is never mutated. Note that `mailtest.New(client)` replaces all registered transports with a fake, so tests using `mailtest.New` should exercise `laravelmailcssinliner.To(...)` or test the wrapped transport directly.

## Supply an in-memory `StylesheetLoader` and ignore external links

**Goal:** Resolve virtual stylesheet keys from an embedded or in-memory map in the framework-free core package, or preserve external `<link rel="stylesheet">` tags without fetching them.

```go
stylesheets := map[string]string{
	"virtual/brand.css": "h1 { color: #1e3a8a; }",
}

inliner, err := mailcssinliner.New(
	mailcssinliner.WithStylesheetLoader(mailcssinliner.StylesheetLoaderFunc(
		func(href string, maxBytes int) (string, error) {
			css, ok := stylesheets[href]
			if !ok {
				return "", mailcssinliner.LoaderError(href, os.ErrNotExist)
			}
			if len(css) > maxBytes {
				return "", mailcssinliner.ErrCSSTooLarge
			}
			return css, nil
		},
	)),
)
```

To leave `<link rel="stylesheet">` tags completely untouched in `<head>` (for example, external web-font links) while still inlining `<style>` blocks and configured CSS files, use `LinkPolicyIgnore`:

```go
inliner, err := mailcssinliner.New(
	mailcssinliner.WithLinkPolicy(mailcssinliner.LinkPolicyIgnore),
	mailcssinliner.WithCSS("p { color: #1f2937; }"),
)
```

**How it works and pitfalls:** Even with a custom `StylesheetLoader`, `Inliner` enforces `MaxCSSBytes`, `MaxCSSRules`, `MaxCSSDeclarations`, and CSS property-name validation on the returned string.
