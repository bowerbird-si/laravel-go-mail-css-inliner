# Migrating from PHP

Map every class, configuration key, and behaviour of `fedeisas/laravel-mail-css-inliner` 6.0.0 to `laravel-go-mail-css-inliner` and review each deliberate difference.

## Concept and API mapping

| PHP (`fedeisas/laravel-mail-css-inliner` 6.0.0) | Go (`laravel-go-mail-css-inliner`) | Notes |
| --- | --- | --- |
| `LaravelMailCssInlinerServiceProvider` | `laravelmailcssinliner.New(...)` | Registered in `laravel.Options.Packages` |
| `config/css-inliner.php` (`css-inliner.css-files`) | `Config.CSSFiles` / `MAIL_CSS_INLINER_CSS_FILES` | Comma-separated env var or `func(*Config)` callback |
| `php artisan vendor:publish` | `laravelmailcssinliner.Config` | Typed Go struct and env vars replace published PHP files |
| `new CssInlinerPlugin($files)` | `mailcssinliner.FromCSSFiles(paths...)` / `mailcssinliner.New(...)` | Framework-free core package |
| `new CssInlinerPlugin($files, $converter)` | `mailcssinliner.New(opts...)` + `WithStylesheetLoader` | Functional options and custom loader |
| `Event::listen(MessageSending::class, ...)` | `laravelmailcssinliner.To(...).Send/Queue/Render` or `WrapTransport` | Explicit helpers while `go.laravel.com` v0.7.0 has no pre-send mail event |
| `CssInlinerPlugin::handleSymfonyEvent(MessageEvent)` | Not applicable | Laravel for Go uses `go.laravel.com/mail`, not Symfony Mailer |
| `<style>` blocks in HTML | Inlined and kept by default (`KeepStyleTags: true`) | `@media` rules remain in `<style>` and are not inlined |
| `<link rel="stylesheet" href="...">` | Opt-in via `AllowedLinkDirs` or `StylesheetLoader` | Exact lowercase `rel="stylesheet"` match; stripped after inlining |
| Non-stylesheet `<link>` tags | Preserved untouched | `<link itemprop="target">`, `<link rel="icon">`, etc. |

## Before and after

### Configuration

PHP (`config/css-inliner.php`):

```php
<?php

return [
    'css-files' => [
        public_path('css/mail.css'),
    ],
];
```

Go (`bootstrap/app.go` or `.env`):

```go
app, err := laravel.New(laravel.Options{
	Packages: []laravel.Package{
		laravelmailcssinliner.New(func(cfg *laravelmailcssinliner.Config) {
			cfg.CSSFiles = append(cfg.CSSFiles, "resources/css/mail.css")
		}),
	},
})
```

### Sending an email

PHP (automatic via `MessageSending` event listener):

```php
Mail::to($user)->send(new OrderShipped($order));
```

Go (explicit `laravelmailcssinliner` fluent mailer):

```go
err := laravelmailcssinliner.To(user).Send(ctx, OrderShipped{Order: order})
```

## Deliberate differences from PHP

Every `diverged` row in [`parity.toml`](../parity.toml) is listed below with what to do instead:

1. **Local `<link rel="stylesheet">` path restriction (`inliner.link_path_restriction`):**
   Local `<link>` paths resolve only inside explicitly configured `AllowedLinkDirs` (empty by default, held via `os.Root`). Traversal (`..`), absolute paths, backslashes, NUL bytes, and escaping symlinks return `mailcssinliner.ErrDisallowedStylesheetPath`.
   *What to do:* add a narrow email CSS directory to `AllowedLinkDirs`, or load shared CSS through `CSSFiles`.

2. **Remote `<link rel="stylesheet">` fetching (`inliner.link_remote_stylesheet`):**
   Remote URLs (`http://`, `https://`, `//`, `file:`, `data:`, and other URI schemes) are disabled by default and return `mailcssinliner.ErrRemoteStylesheetDisabled`.
   *What to do:* pre-load static CSS files with `CSSFiles`, use `LinkPolicyIgnore` to leave external links untouched in `<head>`, or supply a custom `StylesheetLoader` with your own URL allowlist and timeouts.

3. **Cross-source CSS precedence (`inliner.css_precedence`):**
   Applies source order strictly across stylesheets (`<style>` blocks, then configured CSS files, then `<link rel="stylesheet">` files, then extra CSS, then inline `style`), so equal-specificity rules in configured or linked CSS always override earlier `<style>` blocks even when a `<style>` block defines multiple rules. PHP's `tijsverkoyen/css-to-inline-styles` resets rule order indices per CSS source.
   *What to do:* place overriding rules in configured `CSSFiles`, a later `<link rel="stylesheet">`, or `extraCSS`, or increase selector specificity when an embedded `<style>` rule must override shared CSS.

4. **Empty HTML input (`inliner.empty_html`):**
   Empty HTML (`""`) returns `"", nil` rather than throwing PHP 8's `DOMDocument::loadHTML(): ValueError`.

5. **HTML5 serialization (`inliner.html_serialization`):**
   Uses `golang.org/x/net/html` HTML5 serialization rather than libxml2 HTML4 serialization. Doctype casing, attribute ordering, quote escaping, and declaration whitespace may differ while inlined CSS declarations match.

6. **Custom converter (`inliner.custom_converter`):**
   PHP's `CssInlinerPlugin` accepts a replacement `TijsVerkoyen\CssToInlineStyles` instance. Go configures options and custom `StylesheetLoader` implementations through `mailcssinliner.New(...)` rather than swapping the CSS engine.

7. **`data-css-inline="ignore"` (`inliner.ignore_attribute`):**
   PHP inlines every `<style>` block regardless of `data-css-inline` attributes. This port honors `data-css-inline="ignore"` to skip marked `<style>` blocks, stylesheet `<link>` tags, and elements.

8. **Empty-body emails (`mail.empty_body`):**
   PHP's Symfony Mailer `Email::getBody()` throws `LogicException` when an email has no text, HTML, or attachments. Laravel for Go allows empty-body messages (such as provider template emails) and passes them through unchanged without invoking the CSS inliner.

9. **UTF-8 mail bodies (`mail.charset_preserved`):**
   Laravel for Go represents `mail.Email.HTML` and `mail.Email.Text` as UTF-8 strings, so alternate MIME text-part charsets do not apply.

10. **Explicit package registration (`laravel.provider_autodiscovery`):**
   PHP auto-discovers `LaravelMailCssInlinerServiceProvider` via Composer metadata. Laravel for Go registers `laravelmailcssinliner.New()` explicitly in `laravel.Options.Packages`.

11. **Typed configuration (`laravel.config_publish`):**
    Configuration uses `laravelmailcssinliner.Config`, environment variables, and `laravelmailcssinliner.New(...)` callbacks instead of `vendor:publish`.

12. **Explicit mail helpers (`laravel.event.message_sending`):**
    `go.laravel.com` v0.7.0 has no `MessageSending` event or built-in transport hook, so deliver with `laravelmailcssinliner.To(...).Send/Queue/Render`, `InlineEmail`, `InlineMessage`, or `WrapTransport`.

13. **No Symfony Mailer events (`laravel.event.symfony_message`):**
    Laravel for Go uses `go.laravel.com/mail` rather than Symfony Mailer.

## Migration notes

- **CSS precedence:** As in PHP, `<style>` blocks apply first, then configured `CSSFiles` in order, then `<link rel="stylesheet">` files in document order, then `extraCSS`, and finally existing inline `style` attributes.
- **`!important` parity:** Stylesheet `!important` beats higher-specificity normal selectors, existing inline styles beat stylesheet `!important`, and inline `!important` is preserved—matching PHP's `fedeisas/laravel-mail-css-inliner` 6.0.0 fixtures.
- **Transport options and fakes:** `laravelmailcssinliner.To(...).Send(...)` and `.Queue(...)` preserve `mail.Message.Options`, headers, tags, attachments, inline CID images, and `email.Mailable` so `mailtest.New(client)` works with your original mailable types.

## HTML parser differences

The Go inliner preserves entity spelling in comments, including conditional comments. A header cell after an unclosed caption starts a row, just like a data cell. PHP libxml can leave that cell inside the caption. Write explicit caption and row end tags for identical structure.

The Go parser uses HTML5 rules with scripting enabled. It keeps the text of `noscript` but can put the element in the head. It ignores misplaced table tags in `pre` and preserves the following newline. In SVG, CDATA stays text. PHP libxml may emit CDATA delimiters as text and interpret tags inside them.
