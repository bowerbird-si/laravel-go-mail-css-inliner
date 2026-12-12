# Troubleshooting

Diagnose and resolve common errors when configuring `laravel-go-mail-css-inliner` or inlining HTML email bodies.

## `ErrDisallowedStylesheetPath` on a local `<link rel="stylesheet">`

- **Symptom:** `Inline` or `Send` fails with `errors.Is(err, mailcssinliner.ErrDisallowedStylesheetPath)`.
- **Cause:** Local `<link rel="stylesheet" href="...">` resolution is disabled by default (`AllowedLinkDirs` is empty), or the `href` uses an absolute path, `..` traversal, backslashes, control characters, or a symlink escaping the configured directory.
- **Fix:** Add the email CSS directory to `cfg.AllowedLinkDirs` (or `MAIL_CSS_INLINER_ALLOWED_LINK_DIRS`), and use a clean relative path such as `href="brand.css"`. Alternatively, load shared styles via `cfg.CSSFiles` or set `cfg.LinkPolicy = mailcssinliner.LinkPolicyIgnore`.

## `ErrRemoteStylesheetDisabled` on `<link rel="stylesheet" href="https://...">`

- **Symptom:** `Inline` fails with `errors.Is(err, mailcssinliner.ErrRemoteStylesheetDisabled)`.
- **Cause:** Outbound network fetching is disabled by default to prevent SSRF and runtime network failures during email rendering.
- **Fix:** Download static email CSS at build time and pass it in `cfg.CSSFiles`, set `mailcssinliner.LinkPolicyIgnore` to keep external links (such as web fonts) untouched in `<head>`, or provide a custom `StylesheetLoader` with your own host allowlist and timeouts.

## `ErrUnsafeCSSPropertyName`

- **Symptom:** `New` or `Inline` fails with `errors.Is(err, mailcssinliner.ErrUnsafeCSSPropertyName)`.
- **Cause:** A CSS declaration in a `<style>` block, configured file, linked stylesheet, extra CSS, or inline `style` attribute contains a property name whose decoded value (after CSS escape decoding) includes characters unsafe inside an HTML `style="..."` attribute (such as `"`, `'`, `<`, `>`, `&`, `=`, `\`, whitespace, or control characters).
- **Fix:** Check the stylesheet or user-influenced template markup for malformed or escaped property names and remove or sanitize them before inlining.

## `ErrHTMLTooLarge`, `ErrCSSTooLarge`, `ErrOutputTooLarge`, or budget errors

- **Symptom:** `Inline` returns `ErrHTMLTooLarge`, `ErrCSSTooLarge`, `ErrOutputTooLarge`, `ErrTooManyStylesheetLinks`, `ErrTooManyHTMLElements`, `ErrTooManyTagAttributes`, `ErrHTMLNestingTooDeep`, `ErrTooManyCSSRules`, or `ErrTooManyCSSDeclarations`.
- **Cause:** The document or stylesheets exceeded one of the default resource bounds (2 MiB HTML, 1 MiB combined CSS including newline separators, 4 MiB output, 32 stylesheet links, 10,000 elements, 128 attributes per tag, 128 nesting depth, 2,000 CSS rules, 10,000 declarations).
- **Fix:** Trim unused CSS frameworks from email stylesheets (large utility stylesheets quickly exceed email-client limits as well), or raise the specific limit intentionally via `Config` / `MAIL_CSS_INLINER_MAX_*` or `mailcssinliner.WithMax*`.

## `ErrInvalidConfig` or `ErrInvalidConfigPath` at application startup

- **Symptom:** `laravel.New` fails during package registration.
- **Cause:** A file in `CSSFiles` does not exist, is a directory or non-regular file, or is not valid UTF-8; a directory in `AllowedLinkDirs` cannot be opened; `MAIL_CSS_INLINER_LINK_POLICY` is neither `reject` nor `ignore`; or a numeric bound is zero or negative.
- **Fix:** Verify file paths and permissions relative to the application working directory and check `MAIL_CSS_INLINER_*` environment variables.

## Panic: application has no `*laravelmailcssinliner.Service`

- **Symptom:** `laravelmailcssinliner.From(ctx)` or `laravelmailcssinliner.To(...).Send(ctx, m)` panics with `laravel: the application has no services of type *laravelmailcssinliner.Service`.
- **Cause:** `laravelmailcssinliner.New()` was not added to `laravel.Options.Packages` on the application attached to `ctx`, or `ctx` does not carry an application scope.
- **Fix:** Register `laravelmailcssinliner.New()` in `laravel.Options.Packages`, or construct a standalone `*laravelmailcssinliner.Service` with `laravelmailcssinliner.NewService(cfg)` and call methods on that service directly.

## `@media` rules do not appear in inline `style` attributes

- **Symptom:** Rules inside `@media (max-width: 600px)` are not written into `style="..."`.
- **Cause:** CSS media queries cannot be expressed in inline `style` attributes.
- **Fix:** Keep `KeepStyleTags: true` (the default) so original `<style>` blocks and their `@media` rules stay intact in `<head>`.

## `<link rel="STYLESHEET">` was not inlined

- **Symptom:** An uppercase `<link rel="STYLESHEET">` or `<link rel="alternate stylesheet">` stays in `<head>`.
- **Cause:** Matching PHP's `fedeisas/laravel-mail-css-inliner`, only exact lowercase `rel="stylesheet"` tags are extracted for inlining.
- **Fix:** Use lowercase `rel="stylesheet"`.
