# Threat model: `laravel-go-mail-css-inliner`

## Scope and trust boundaries

`laravel-go-mail-css-inliner` parses HTML email bodies and CSS stylesheets and writes inlined CSS declarations into HTML `style` attributes.

### Trusted inputs

- Application configuration (`laravelmailcssinliner.Config`, `mailcssinliner.Option`), including explicitly configured `CSSFiles` paths and explicitly configured `AllowedLinkDirs` directories.
- Application templates and static stylesheets stored under operator-controlled directories.

### Untrusted or semi-trusted inputs

- Rendered HTML email bodies, which may interpolate user-supplied strings (names, comments, messages, markdown output, or third-party HTML snippets).
- `<link rel="stylesheet" href="...">` attributes embedded in HTML bodies.
- `<style>` blocks embedded in HTML bodies.

## Threats and mitigations

### 1. Local file disclosure via `<link rel="stylesheet" href="...">`

- **Risk:** Untrusted markup in an email body could inject `<link rel="stylesheet" href="/etc/passwd">` or path-traversal sequences (`../../secret.env`) to cause the inliner to read files outside intended stylesheet directories.
- **Mitigation:**
  - The underlying CSS inliner receives only an in-memory parsed HTML tree; it never performs ambient filesystem or network I/O.
  - Configured `CSSFiles` are opened nonblockingly (`O_NONBLOCK` on Unix), verified via `File.Stat().Mode().IsRegular()` on the opened file descriptor, checked for valid UTF-8, and read within `MaxCSSBytes`.
  - `<link rel="stylesheet" href="...">` resolution is disabled by default (`AllowedLinkDirs` is empty).
  - When `AllowedLinkDirs` is configured, each directory is opened once at construction time as a held `*os.Root` capability handle. Every `href` is validated before opening (rejecting control characters, empty strings, URI schemes, NUL bytes, backslashes, colons, leading `/`, and `..` segments), opened relative to the held `*os.Root` handle with `O_NONBLOCK` on Unix, verified via `File.Stat().Mode().IsRegular()`, and read up to the remaining `MaxCSSBytes` budget. Keep allowed directories owned and writable only by trusted operators.

### 2. Server-side request forgery (SSRF) via remote stylesheets

- **Risk:** `<link rel="stylesheet" href="https://...">` or protocol-relative `href="//..."` could trigger outbound HTTP requests to internal services or metadata endpoints.
- **Mitigation:**
  - Outbound HTTP fetching is completely absent from the core package (no `net/http` client usage).
  - Remote and scheme-qualified URLs (`http://`, `https://`, `//`, `file:`, `data:`, etc.) are rejected by default with `ErrRemoteStylesheetDisabled`. Callers requiring external stylesheets must explicitly supply a custom `StylesheetLoader` and enforce their own URL allowlist, timeouts, and size limits.

### 3. Denial of service (memory and CPU exhaustion)

- **Risk:** Oversized HTML bodies, huge stylesheets, deeply nested markup, or excessive `<link>` tags could exhaust memory or CPU during email rendering or queued mail delivery.
- **Mitigation:**
  - Configurable hard limits enforced before or during expensive work:
    - `MaxHTMLBytes` (default 2 MiB) checked before parsing HTML.
    - Linear `O(n)` pre-scan rejecting `MaxElements` (default 10,000) and `MaxAttributesPerTag` (default 128) before HTML parsing runs.
    - Iterative HTML tree traversal enforcing `MaxNestingDepth` (default 128), `MaxElements`, and `MaxAttributesPerTag` on the parsed DOM.
    - `MaxCSSBytes` (default 1 MiB, including separator newlines) enforced cumulatively with bounded reads (`io.LimitReader`).
    - `MaxCSSRules` (default 2,000), `MaxCSSDeclarations` (default 10,000, charging selector-declaration pairs), per-selector length (512 bytes) and clause complexity (24 clauses), at-rule nesting depth (32), and cumulative selector-element-declaration work cap (2,000,000) enforced before transformation.
    - `MaxOutputBytes` (default 4 MiB) enforced before transformation via base byte counting and per-element escaped expansion projection, and again via a streaming `boundedWriter` passed to `html.Render`.
    - `MaxLinkTags` (default 32) limiting `<link rel="stylesheet">` tags per document.
  - Native Go fuzz targets (`fuzz_test.go`) exercise HTML inlining, CSS validation, and link path resolution on arbitrary inputs.

### 4. HTML attribute injection via CSS inlining

- **Risk:** CSS property names containing CSS escapes (such as `\22` -> `"`) or malformed CSS could attempt to break out of double-quoted `style="..."` attributes during serialization and inject arbitrary HTML attributes.
- **Mitigation:**
  - Every CSS declaration across `<style>` blocks (HTML and SVG), configured CSS files, `<link>` stylesheets, extra CSS, and every retained inline `style` attribute (after `golang.org/x/net/html` HTML5 tokenization retains only the first occurrence of duplicate attributes) is tokenized with CSS Syntax Level 3 escape decoding before inlining; unsafe decoded property names fail closed with `ErrUnsafeCSSPropertyName`.

  - Modified `style` attributes are re-validated before serialization.
  - After serialization, the output HTML is reparsed with `golang.org/x/net/html` to verify retained elements match 1-to-1, each element has at most one `style` attribute, and inlining never introduced any HTML attribute other than `style`.
  - This package does not sanitize untrusted HTML against pre-existing XSS (for example `<script>` tags or event handler attributes already in the input HTML). Applications interpolating untrusted HTML into emails must sanitize it before or after inlining.

### 5. Information disclosure in errors and logs

- **Risk:** Error messages could leak filesystem paths, URL credentials, signed query parameters, or email content into logs.
- **Mitigation:**
  - `Error.Error()` renders only the sentinel kind and package-controlled redacted message (never raw OS paths or raw loader error strings), while `Error.Unwrap()` preserves the underlying cause for programmatic inspection.
  - Custom `StylesheetLoader` errors are normalized at the loader boundary so untrusted URLs, credentials, query strings, and fragments cannot leak through `Error.Error()`.
  - Untrusted `href` values included in diagnostics have query strings and fragments stripped, URL userinfo redacted, control characters replaced, and length truncated to 96 runes.
  - Synthetic addresses (`@example.test`) are used throughout all tests, fixtures, and documentation.
