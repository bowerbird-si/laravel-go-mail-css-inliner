# Changelog

All notable changes to this package. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow the package standards'
versioning rules: while the version is `0.x`, a minor release may break, a patch never does.

## [Unreleased]

## [0.5.0] - 2026-12-30

### Changed

- **Breaking:** Preserve character references in comments, header cells after a caption and newlines after ignored table tags in preformatted text. The Version constant now matches the module release.

### Migration from 0.4

Update serialized HTML snapshots. For example, `<!-- &#65; -->` used to become `<!-- A -->` and now stays `<!-- &#65; -->`. Use explicit table rows and close captions before the first row.

## [0.4.0] - 2026-12-28

Requires `go.laravel.com` v0.7.0 (was v0.5.0).

### Changed

- **Breaking:** requires `go.laravel.com` v0.7.0 (was v0.5.0).

### Migration from 0.3

Before, your application's `go.mod` listed:

```go
require (
    github.com/bowerbird-si/laravel-go-mail-css-inliner v0.3.0
    go.laravel.com v0.5.0
)
```

Update both dependencies:

```sh
go get go.laravel.com@v0.7.0 github.com/bowerbird-si/laravel-go-mail-css-inliner@v0.4.0
go mod tidy
```

After, your `go.mod` should list:

```go
require (
    github.com/bowerbird-si/laravel-go-mail-css-inliner v0.4.0
    go.laravel.com v0.7.0
)
```

No package API changes are needed.

## [0.3.0] - 2026-12-22

Requires `go.laravel.com` v0.5.0 (was v0.4.0).

### Changed

- **Breaking:** requires `go.laravel.com` v0.5.0 (was v0.4.0).
- Updated `mail.Mailable` examples and tests for Laravel for Go v0.5.0's `Build(ctx context.Context) mail.Message` signature.
- Upgraded package kit scaffolding to `kit-v0.3.31`.

### Migration from 0.2

Before, your application's `go.mod` listed:

```go
require (
    github.com/bowerbird-si/laravel-go-mail-css-inliner v0.2.0
    go.laravel.com v0.4.0
)
```

Update both dependencies:

```sh
go get go.laravel.com@v0.5.0 github.com/bowerbird-si/laravel-go-mail-css-inliner@v0.3.0
go mod tidy
```

After, your `go.mod` should list:

```go
require (
    github.com/bowerbird-si/laravel-go-mail-css-inliner v0.3.0
    go.laravel.com v0.5.0
)
```

Update your `mail.Mailable` implementations to accept `context.Context`:

```go
// Before (go.laravel.com v0.4.0)
func (m OrderShipped) Build() mail.Message

// After (go.laravel.com v0.5.0)
func (m OrderShipped) Build(ctx context.Context) mail.Message
```

## [0.2.0] - 2026-12-17

Requires `go.laravel.com` v0.4.0 (was v0.3.0).

### Changed

- **Breaking:** requires `go.laravel.com` v0.4.0 (was v0.3.0).

### Migration from 0.1

Before, your application's `go.mod` listed:

```go
require (
    github.com/bowerbird-si/laravel-go-mail-css-inliner v0.1.0
    go.laravel.com v0.3.0
)
```

Update both dependencies:

```sh
go get go.laravel.com@v0.4.0 github.com/bowerbird-si/laravel-go-mail-css-inliner@v0.2.0
go mod tidy
```

After, your `go.mod` should list:

```go
require (
    github.com/bowerbird-si/laravel-go-mail-css-inliner v0.2.0
    go.laravel.com v0.4.0
)
```

No package API changes are needed.

## [0.1.0] - 2026-12-12

Requires `go.laravel.com` 0.3 and Go 1.27.

### Added

- Framework-free root package `mailcssinliner` with `Inliner`, `Options` functional options, `LinkPolicy`, `StylesheetLoader`, `InlineHTML`, `InlineHTMLWithCSS`, `FromCSSFiles`, and typed sentinel `Error` with redacted diagnostics.
- Security controls: `os.Root`-contained local stylesheet link resolution, nonblocking regular-file UTF-8 opens for configured and linked stylesheets, disabled remote stylesheet fetching by default, CSS Syntax Level 3 escape-decoding property-name validation, pre-transform selector/output expansion budgeting, streaming bounded HTML output rendering, and 1-to-1 post-inlining DOM verification.
- Laravel for Go 0.3 adapter subpackage `laravelmailcssinliner` with `New`, `Config`, `ConfigFromEnv`, `Service`, `From`, `To`, `Use`, `Send`, `Queue`, `Render`, `Service.InlineEmail`, `Service.InlineMessage`, and `Service.WrapTransport`.
- 41 shared PHP 8.5 conformance fixtures from `fedeisas/laravel-mail-css-inliner` 6.0.0 (`level = full`: 25 covered, 13 diverged, 0 planned), native Go fuzz targets (`FuzzInlineHTML`, `FuzzResolveAllowedLink`), and user documentation under `docs/`.
