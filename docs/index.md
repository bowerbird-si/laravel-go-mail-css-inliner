# laravel-go-mail-css-inliner

Go port of [`fedeisas/laravel-mail-css-inliner`](https://github.com/fedeisas/laravel-mail-css-inliner): inline CSS from style blocks and stylesheets into HTML emails for Laravel for Go.

The package parses `<style>` blocks, configured CSS files, and opt-in allowlisted `<link rel="stylesheet">` tags, then writes matching declarations into HTML `style` attributes while keeping `@media` rules intact. Use `laravelmailcssinliner` with Laravel for Go v0.5.0, or import the root `mailcssinliner` package directly without a framework.

| If you want to... | Read |
| --- | --- |
| Install the module and inline your first email | [Getting started](getting-started.md) |
| Configure CSS files, allowed link directories, and bounds | [Configuration](configuration.md) |
| Follow end-to-end recipes for views, links, transports, and core usage | [Cookbook](cookbook.md) |
| Test inlined emails with `mailtest.New` and standalone services | [Testing](testing.md) |
| Map PHP calls, config keys, and differences to Go | [Migrating from PHP](migrating-from-php.md) |
| Diagnose configuration, path, size, or property-name errors | [Troubleshooting](troubleshooting.md) |
| Review trust boundaries, link containment, and resource limits | [Security](security.md) |

Community package, not affiliated with Laravel.
