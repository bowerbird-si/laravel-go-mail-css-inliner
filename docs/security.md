# Security

Review the trust boundaries, CSS property-name validation, `os.Root` link containment, disabled network access, and resource bounds enforced by `laravel-go-mail-css-inliner`.

## Trust boundaries

- **Trusted:** Operator-supplied configuration (`laravelmailcssinliner.Config`, `mailcssinliner.Option`), including explicit `CSSFiles` paths and explicit `AllowedLinkDirs` roots.
- **Untrusted or semi-trusted:** Rendered HTML email bodies (which may interpolate user names, comments, or third-party markup), `<style>` blocks inside those bodies, and `<link rel="stylesheet" href="...">` attributes inside HTML.

## Controls built into the package

### No ambient filesystem or network access during inlining

The inliner operates strictly on an in-memory parsed HTML tree and pre-validated CSS strings. Outbound HTTP fetching is absent from the core package; remote and scheme-qualified stylesheet links (`http://`, `https://`, `//`, `file:`, `data:`, and other RFC 3986 URI schemes) fail closed with `mailcssinliner.ErrRemoteStylesheetDisabled`.

### Strict `<link rel="stylesheet">` containment

- **Disabled by default:** `AllowedLinkDirs` is empty and `LinkPolicy` defaults to `mailcssinliner.LinkPolicyReject`. Any `<link rel="stylesheet">` tag in HTML fails closed with `ErrDisallowedStylesheetPath` or `ErrRemoteStylesheetDisabled`.
- **Held `os.Root` directory handles:** Each configured `AllowedLinkDirs` path is opened once at construction time via `os.OpenRoot`. Every `<link>` `href` is validated before filesystem access (rejecting control characters, empty strings, URI schemes, NUL bytes, backslashes, colons, leading `/`, and `..` segments), opened relative to the held `*os.Root` handle with `O_NONBLOCK` on Unix, verified as a regular file via `File.Stat().Mode().IsRegular()`, checked for valid UTF-8, and read within the remaining `MaxCSSBytes` budget.
- **Configured CSS files:** Files listed in `CSSFiles` are also opened nonblockingly, checked as regular UTF-8 files, and read within `MaxCSSBytes` so FIFOs or directories fail immediately.

### CSS property-name validation and post-inlining verification

- Every CSS declaration across `<style>` blocks (HTML and SVG), configured CSS files, `<link>` stylesheets, per-call `extraCSS`, and every retained inline `style` attribute (after `golang.org/x/net/html` HTML5 tokenization discards subsequent duplicate attributes) is tokenized with CSS Syntax Level 3 escape decoding before inlining. Decoded property names containing `"`, `'`, `<`, `>`, `&`, `=`, `;`, `:`, `\`, `/`, backticks, brackets, whitespace, control characters, or replacement characters (`\0` / invalid surrogates) fail closed with `mailcssinliner.ErrUnsafeCSSPropertyName`.

- Modified `style` attributes are re-validated before serialization.
- Before selector expansion runs, a pre-transform projection checks base output size, selector length and clause complexity, cumulative selector-element-declaration applications, and projected escaped output bytes against `MaxOutputBytes`.
- After rendering HTML through a streaming `boundedWriter`, the serialized HTML is reparsed with `golang.org/x/net/html` to confirm retained elements match 1-to-1, each element carries at most one `style` attribute, and inlining never introduced any HTML attribute other than `style`.

### Resource bounds

All bounds are enforced before or during reading, parsing, and streaming serialization:

| Limit | Default | Protects against |
| --- | --- | --- |
| `MaxHTMLBytes` | 2 MiB | Oversized HTML bodies |
| `MaxOutputBytes` | 4 MiB | Style-expansion output amplification during serialization |
| `MaxCSSBytes` | 1 MiB | Oversized configured, linked, or per-call CSS (including newline separators) |
| `MaxLinkTags` | 32 | Documents with excessive `<link rel="stylesheet">` tags |
| `MaxNestingDepth` | 128 | Deeply nested HTML documents |
| `MaxElements` | 10,000 | Excessive DOM element counts |
| `MaxAttributesPerTag` | 128 | Excessive attributes on a single HTML start tag |
| `MaxCSSRules` | 2,000 | Excessive selector-matching work |
| `MaxCSSDeclarations` | 10,000 | Excessive declaration processing (plus a 2,000,000 element-declaration work cap) |

### Fuzzing and threat model

Native Go fuzz targets (`FuzzInlineHTML` and `FuzzResolveAllowedLink` in `fuzz_test.go`, with committed corpus under `testdata/fuzz/`) exercise arbitrary HTML, CSS, and stylesheet `href` inputs against tight bounds and a directory-escape canary. See the [threat model](../design/threat-model.md).

## What your application must still do

- **Sanitize untrusted HTML:** CSS inlining parses and serializes HTML, but it is not an HTML sanitizer. If your email templates interpolate untrusted HTML from users (rather than escaped plain text), sanitize it before or after inlining.
- **Keep `AllowedLinkDirs` narrow:** Point `AllowedLinkDirs` only at a dedicated operator-owned directory of public email stylesheets, never at your repository root or `/`.
- **Harden custom `StylesheetLoader` implementations:** If you install a custom `StylesheetLoader` that reads from storage or the network, enforce your own host allowlist, scheme checks, redirect policy, and timeouts.

## Reporting a vulnerability

See [SECURITY.md](../SECURITY.md) for private vulnerability reporting and supported release lines.
