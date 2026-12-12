# Changelog

All notable changes to this package. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow the package standards'
versioning rules: while the version is `0.x`, a minor release may break, a patch never does.

## [Unreleased]

## [0.1.0] - 2026-12-12

Requires `go.laravel.com` 0.3 and Go 1.27.

### Added

- Framework-free root package `mailcssinliner` with `Inliner`, `Options` functional options, `LinkPolicy`, `StylesheetLoader`, `InlineHTML`, `InlineHTMLWithCSS`, `FromCSSFiles`, and typed sentinel `Error` with redacted diagnostics.
- Security controls: `os.Root`-contained local stylesheet link resolution, nonblocking regular-file UTF-8 opens for configured and linked stylesheets, disabled remote stylesheet fetching by default, CSS Syntax Level 3 escape-decoding property-name validation, pre-transform selector/output expansion budgeting, streaming bounded HTML output rendering, and 1-to-1 post-inlining DOM verification.
- Laravel for Go 0.3 adapter subpackage `laravelmailcssinliner` with `New`, `Config`, `ConfigFromEnv`, `Service`, `From`, `To`, `Use`, `Send`, `Queue`, `Render`, `Service.InlineEmail`, `Service.InlineMessage`, and `Service.WrapTransport`.
- 41 shared PHP 8.5 conformance fixtures from `fedeisas/laravel-mail-css-inliner` 6.0.0 (`level = full`: 25 covered, 13 diverged, 0 planned), native Go fuzz targets (`FuzzInlineHTML`, `FuzzResolveAllowedLink`), and user documentation under `docs/`.
