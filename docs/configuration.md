# Configuration

Configure shared CSS files, allowed stylesheet link directories, output flags, and resource bounds through environment variables or `laravelmailcssinliner.Config`.

## Environment variables

`laravelmailcssinliner.Package.Register` reads `MAIL_CSS_INLINER_*` variables from `app.Env()` on startup. Every setting has a safe default, so the package boots with no variables set.

| Environment variable | Struct field | Default | Meaning |
| --- | --- | --- | --- |
| `MAIL_CSS_INLINER_CSS_FILES` | `CSSFiles` | `[]` | Comma-separated CSS file paths always included when inlining (PHP: `css-inliner.css-files`) |
| `MAIL_CSS_INLINER_ALLOWED_LINK_DIRS` | `AllowedLinkDirs` | `[]` | Comma-separated base directories allowed for `<link rel="stylesheet">` resolution |
| `MAIL_CSS_INLINER_KEEP_STYLE_TAGS` | `KeepStyleTags` | `true` | Keep `<style>` blocks in the output so `@media` queries remain active |
| `MAIL_CSS_INLINER_KEEP_LINK_TAGS` | `KeepLinkTags` | `false` | Keep inlined `<link rel="stylesheet">` tags in the output |
| `MAIL_CSS_INLINER_KEEP_CLASSES` | `KeepClasses` | `true` | Keep `class` attributes on HTML elements |
| `MAIL_CSS_INLINER_KEEP_IDS` | `KeepIDs` | `true` | Keep `id` attributes on HTML elements |
| `MAIL_CSS_INLINER_MINIFY_CSS` | `MinifyCSS` | `false` | Omit spaces after colons and trailing semicolons in generated `style` attributes |
| `MAIL_CSS_INLINER_MAX_HTML_BYTES` | `MaxHTMLBytes` | `2097152` (2 MiB) | Maximum input HTML byte length |
| `MAIL_CSS_INLINER_MAX_OUTPUT_BYTES` | `MaxOutputBytes` | `4194304` (4 MiB) | Maximum serialized HTML output byte length |
| `MAIL_CSS_INLINER_MAX_CSS_BYTES` | `MaxCSSBytes` | `1048576` (1 MiB) | Maximum combined byte length of configured, linked, and extra CSS |
| `MAIL_CSS_INLINER_MAX_LINK_TAGS` | `MaxLinkTags` | `32` | Maximum `<link rel="stylesheet">` tags processed per document |
| `MAIL_CSS_INLINER_MAX_NESTING_DEPTH` | `MaxNestingDepth` | `128` | Maximum HTML element nesting depth |
| `MAIL_CSS_INLINER_MAX_ELEMENTS` | `MaxElements` | `10000` | Maximum HTML elements per document |
| `MAIL_CSS_INLINER_MAX_ATTRIBUTES_PER_TAG` | `MaxAttributesPerTag` | `128` | Maximum attributes on any single HTML start tag |
| `MAIL_CSS_INLINER_MAX_CSS_RULES` | `MaxCSSRules` | `2000` | Maximum CSS rules and selectors across all CSS sources |
| `MAIL_CSS_INLINER_MAX_CSS_DECLARATIONS` | `MaxCSSDeclarations` | `10000` | Maximum CSS declarations across all sources and inline styles |
| `MAIL_CSS_INLINER_LINK_POLICY` | `LinkPolicy` | `reject` | Policy for `<link rel="stylesheet">` tags: `reject` or `ignore` |

Example `.env` settings:

```dotenv
MAIL_CSS_INLINER_CSS_FILES=resources/css/mail-base.css,resources/css/mail-brand.css
MAIL_CSS_INLINER_ALLOWED_LINK_DIRS=resources/css/mail
MAIL_CSS_INLINER_KEEP_STYLE_TAGS=true
```

## Configuring in code

Pass one or more `func(cfg *laravelmailcssinliner.Config)` callbacks to `laravelmailcssinliner.New`:

```go
pkg := laravelmailcssinliner.New(func(cfg *laravelmailcssinliner.Config) {
	cfg.CSSFiles = append(cfg.CSSFiles, "resources/css/mail-theme.css")
	cfg.AllowedLinkDirs = append(cfg.AllowedLinkDirs, "resources/css/mail")
	cfg.LinkPolicy = mailcssinliner.LinkPolicyReject
	cfg.MaxHTMLBytes = 512 * 1024
	cfg.MaxCSSBytes = 256 * 1024
	cfg.MaxLinkTags = 8
})
```

Callbacks run after `MAIL_CSS_INLINER_*` environment variables are loaded. Files in `CSSFiles` load in order; later rules override earlier rules at equal selector specificity.

## Link policy

`mailcssinliner.LinkPolicy` controls `<link rel="stylesheet" href="...">` handling:

- `mailcssinliner.LinkPolicyReject` (default): resolves local relative paths strictly inside `AllowedLinkDirs` (or via a custom `StylesheetLoader`), strips resolved `<link rel="stylesheet">` tags (unless `KeepLinkTags` is `true`), and fails closed with `ErrRemoteStylesheetDisabled` or `ErrDisallowedStylesheetPath` for any remote URL or disallowed path.
- `mailcssinliner.LinkPolicyIgnore`: skips loading `<link rel="stylesheet">` tags from disk or network and leaves them untouched in the HTML output. Configured CSS files and `<style>` blocks still inline.

Non-stylesheet `<link>` tags (such as `<link itemprop="target">` or `<link rel="icon">`) are always preserved untouched under both policies.

## Startup validation

During `Package.Register`:

1. `Config.Validate()` rejects zero or negative resource bounds (`ErrInvalidConfig`), unknown `LinkPolicy` values, and empty or NUL-containing paths.
2. `Config.BuildInliner()` opens every configured CSS file as a regular UTF-8 file within `MaxCSSBytes`, validates configured CSS property names, and opens every `AllowedLinkDirs` entry as a held `*os.Root` handle.

Invalid configuration stops `laravel.New` immediately rather than failing later when the first email is sent.

## Core package options

When using the root `mailcssinliner` package directly, configure the same settings with functional `Option` helpers:

```go
inliner, err := mailcssinliner.New(
	mailcssinliner.WithCSSFiles("resources/css/mail-base.css"),
	mailcssinliner.WithAllowedLinkDir("resources/css/mail"),
	mailcssinliner.WithKeepStyleTags(true),
	mailcssinliner.WithKeepLinkTags(false),
	mailcssinliner.WithMaxHTMLBytes(1024*1024),
	mailcssinliner.WithMaxCSSBytes(256*1024),
	mailcssinliner.WithMaxLinkTags(16),
	mailcssinliner.WithLinkPolicy(mailcssinliner.LinkPolicyReject),
)
```
