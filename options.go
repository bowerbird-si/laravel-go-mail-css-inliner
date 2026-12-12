package mailcssinliner

import (
	"fmt"
	"slices"
)

const (
	// DefaultMaxHTMLBytes is the default maximum input HTML size in bytes (2 MiB).
	DefaultMaxHTMLBytes = 2 * 1024 * 1024
	// DefaultMaxOutputBytes is the default maximum serialized HTML output size in bytes (4 MiB).
	DefaultMaxOutputBytes = 4 * 1024 * 1024
	// DefaultMaxCSSBytes is the default maximum combined CSS size in bytes across
	// configured files, stylesheet links, and extra CSS (1 MiB).
	DefaultMaxCSSBytes = 1024 * 1024
	// DefaultMaxLinkTags is the default maximum number of <link rel="stylesheet">
	// tags processed per HTML document.
	DefaultMaxLinkTags = 32
	// DefaultMaxNestingDepth is the default maximum HTML element nesting depth.
	DefaultMaxNestingDepth = 128
	// DefaultMaxElements is the default maximum number of HTML elements per document.
	DefaultMaxElements = 10_000
	// DefaultMaxAttributesPerTag is the default maximum number of attributes on a single HTML start tag.
	DefaultMaxAttributesPerTag = 128
	// DefaultMaxCSSRules is the default maximum number of CSS rules/selectors processed per document.
	DefaultMaxCSSRules = 2_000
	// DefaultMaxCSSDeclarations is the default maximum number of CSS declarations processed per document.
	DefaultMaxCSSDeclarations = 10_000
)

// LinkPolicy controls how [Inliner] handles <link rel="stylesheet"> tags found
// in HTML documents.
type LinkPolicy uint8

const (
	// LinkPolicyReject resolves stylesheet links only against explicitly
	// configured allowed directories or a custom [StylesheetLoader], and fails
	// closed if any link is remote or disallowed. This is the default policy.
	LinkPolicyReject LinkPolicy = iota
	// LinkPolicyIgnore skips loading <link rel="stylesheet"> tags from disk or
	// network and leaves them untouched in the serialized HTML output.
	LinkPolicyIgnore
)

// String formats p for diagnostics.
func (p LinkPolicy) String() string {
	switch p {
	case LinkPolicyReject:
		return "reject"
	case LinkPolicyIgnore:
		return "ignore"
	default:
		return fmt.Sprintf("LinkPolicy(%d)", uint8(p))
	}
}

// StylesheetLoader loads CSS text for <link rel="stylesheet" href="..."> tags
// discovered in HTML documents.
//
// By default [Inliner] never fetches remote URLs and only resolves local
// stylesheet links inside explicitly configured directories via
// [WithAllowedLinkDir]. Callers that need custom resolution (such as in-memory
// asset maps or an allowlisted fetcher) may implement StylesheetLoader and
// attach it with [WithStylesheetLoader].
//
// Implementations must be safe for concurrent use because [Inliner.Inline] and
// [Inliner.InlineWithCSS] may invoke Load from multiple goroutines at once.
type StylesheetLoader interface {
	// Load loads CSS text for href, enforcing a maximum response size of
	// maxBytes. Return an error if href is rejected or cannot be loaded.
	Load(href string, maxBytes int) (string, error)
}

// StylesheetLoaderFunc adapts a function to the [StylesheetLoader] interface.
type StylesheetLoaderFunc func(href string, maxBytes int) (string, error)

// Load calls f(href, maxBytes).
func (f StylesheetLoaderFunc) Load(href string, maxBytes int) (string, error) {
	return f(href, maxBytes)
}

// Options describes the active inlining behaviour and resource bounds of an
// [Inliner].
type Options struct {
	// KeepStyleTags keeps original <style> tags in the output after inlining
	// (default true, matching PHP so @media rules remain active in email clients).
	KeepStyleTags bool
	// KeepLinkTags keeps <link rel="stylesheet"> tags in the output after
	// inlining (default false, matching PHP which strips inlined stylesheet
	// links). Forced to true when LinkPolicy is [LinkPolicyIgnore].
	KeepLinkTags bool
	// KeepClasses keeps class attributes on HTML elements (default true).
	KeepClasses bool
	// KeepIDs keeps id attributes on HTML elements (default true).
	KeepIDs bool
	// MinifyCSS omits spaces after colons and trailing semicolons in generated
	// style attributes (default false).
	MinifyCSS bool
	// MaxHTMLBytes limits input HTML byte length (default [DefaultMaxHTMLBytes]).
	MaxHTMLBytes int
	// MaxOutputBytes limits serialized HTML output byte length (default [DefaultMaxOutputBytes]).
	MaxOutputBytes int
	// MaxCSSBytes limits combined external CSS byte length (default [DefaultMaxCSSBytes]).
	MaxCSSBytes int
	// MaxLinkTags limits <link rel="stylesheet"> tags per document (default [DefaultMaxLinkTags]).
	MaxLinkTags int
	// MaxNestingDepth limits HTML element nesting depth (default [DefaultMaxNestingDepth]).
	MaxNestingDepth int
	// MaxElements limits total HTML elements per document (default [DefaultMaxElements]).
	MaxElements int
	// MaxAttributesPerTag limits attributes on any single HTML start tag (default [DefaultMaxAttributesPerTag]).
	MaxAttributesPerTag int
	// MaxCSSRules limits CSS rules/selectors across all sources (default [DefaultMaxCSSRules]).
	MaxCSSRules int
	// MaxCSSDeclarations limits CSS declarations across all sources and inline styles (default [DefaultMaxCSSDeclarations]).
	MaxCSSDeclarations int
	// LinkPolicy controls how <link rel="stylesheet"> tags are handled (default [LinkPolicyReject]).
	LinkPolicy LinkPolicy
}

// DefaultOptions returns a copy of the default [Options].
func DefaultOptions() Options {
	return Options{
		KeepStyleTags:       true,
		KeepLinkTags:        false,
		KeepClasses:         true,
		KeepIDs:             true,
		MinifyCSS:           false,
		MaxHTMLBytes:        DefaultMaxHTMLBytes,
		MaxOutputBytes:      DefaultMaxOutputBytes,
		MaxCSSBytes:         DefaultMaxCSSBytes,
		MaxLinkTags:         DefaultMaxLinkTags,
		MaxNestingDepth:     DefaultMaxNestingDepth,
		MaxElements:         DefaultMaxElements,
		MaxAttributesPerTag: DefaultMaxAttributesPerTag,
		MaxCSSRules:         DefaultMaxCSSRules,
		MaxCSSDeclarations:  DefaultMaxCSSDeclarations,
		LinkPolicy:          LinkPolicyReject,
	}
}

type cssSourceKind uint8

const (
	cssSourceFile cssSourceKind = iota
	cssSourceRaw
)

type cssSource struct {
	kind  cssSourceKind
	value string
}

type builderConfig struct {
	sources         []cssSource
	allowedLinkDirs []string
	loader          StylesheetLoader
	options         Options
}

// Option configures an [Inliner] constructed by [New].
type Option func(*builderConfig)

// WithCSSFile adds a trusted CSS file path whose contents are always included
// during inlining.
//
// PHP equivalent: an entry in config('css-inliner.css-files').
func WithCSSFile(path string) Option {
	return func(c *builderConfig) {
		c.sources = append(c.sources, cssSource{kind: cssSourceFile, value: path})
	}
}

// WithCSSFiles adds multiple trusted CSS file paths in order.
//
// PHP equivalent: config('css-inliner.css-files') / CssInlinerPlugin::__construct($filesToInline).
func WithCSSFiles(paths ...string) Option {
	cloned := slices.Clone(paths)
	return func(c *builderConfig) {
		for _, p := range cloned {
			c.sources = append(c.sources, cssSource{kind: cssSourceFile, value: p})
		}
	}
}

// WithCSS adds raw CSS text directly without reading from disk.
func WithCSS(css string) Option {
	return func(c *builderConfig) {
		c.sources = append(c.sources, cssSource{kind: cssSourceRaw, value: css})
	}
}

// WithAllowedLinkDir adds a directory under which relative
// <link rel="stylesheet" href="..."> paths may be resolved.
//
// Each directory is opened once as a held [os.Root] capability handle when
// [New] runs so traversal, absolute paths, and escaping symlinks are rejected
// at open time.
func WithAllowedLinkDir(dir string) Option {
	return func(c *builderConfig) {
		c.allowedLinkDirs = append(c.allowedLinkDirs, dir)
	}
}

// WithAllowedLinkDirs adds multiple allowed link directories in order.
func WithAllowedLinkDirs(dirs ...string) Option {
	cloned := slices.Clone(dirs)
	return func(c *builderConfig) {
		c.allowedLinkDirs = append(c.allowedLinkDirs, cloned...)
	}
}

// WithStylesheetLoader installs a custom [StylesheetLoader] for
// <link rel="stylesheet"> tags.
func WithStylesheetLoader(loader StylesheetLoader) Option {
	return func(c *builderConfig) {
		c.loader = loader
	}
}

// WithLinkPolicy sets how <link rel="stylesheet"> tags are handled.
func WithLinkPolicy(policy LinkPolicy) Option {
	return func(c *builderConfig) {
		c.options.LinkPolicy = policy
	}
}

// WithKeepStyleTags sets whether original <style> tags remain in the output
// after inlining (default true).
func WithKeepStyleTags(keep bool) Option {
	return func(c *builderConfig) {
		c.options.KeepStyleTags = keep
	}
}

// WithKeepLinkTags sets whether inlined <link rel="stylesheet"> tags remain in
// the output (default false). Ignored when [LinkPolicyIgnore] is active.
func WithKeepLinkTags(keep bool) Option {
	return func(c *builderConfig) {
		c.options.KeepLinkTags = keep
	}
}

// WithKeepClasses sets whether class attributes remain on HTML elements
// (default true).
func WithKeepClasses(keep bool) Option {
	return func(c *builderConfig) {
		c.options.KeepClasses = keep
	}
}

// WithKeepIDs sets whether id attributes remain on HTML elements (default true).
func WithKeepIDs(keep bool) Option {
	return func(c *builderConfig) {
		c.options.KeepIDs = keep
	}
}

// WithMinifyCSS sets whether generated style attributes omit spaces after
// colons and trailing semicolons (default false).
func WithMinifyCSS(minify bool) Option {
	return func(c *builderConfig) {
		c.options.MinifyCSS = minify
	}
}

// WithMaxHTMLBytes sets the maximum input HTML byte length.
func WithMaxHTMLBytes(n int) Option {
	return func(c *builderConfig) {
		c.options.MaxHTMLBytes = n
	}
}

// WithMaxOutputBytes sets the maximum serialized HTML output byte length.
func WithMaxOutputBytes(n int) Option {
	return func(c *builderConfig) {
		c.options.MaxOutputBytes = n
	}
}

// WithMaxCSSBytes sets the maximum combined CSS byte length across configured
// files, stylesheet links, and extra CSS.
func WithMaxCSSBytes(n int) Option {
	return func(c *builderConfig) {
		c.options.MaxCSSBytes = n
	}
}

// WithMaxLinkTags sets the maximum number of <link rel="stylesheet"> tags per
// document.
func WithMaxLinkTags(n int) Option {
	return func(c *builderConfig) {
		c.options.MaxLinkTags = n
	}
}

// WithMaxNestingDepth sets the maximum HTML element nesting depth.
func WithMaxNestingDepth(n int) Option {
	return func(c *builderConfig) {
		c.options.MaxNestingDepth = n
	}
}

// WithMaxElements sets the maximum number of HTML elements per document.
func WithMaxElements(n int) Option {
	return func(c *builderConfig) {
		c.options.MaxElements = n
	}
}

// WithMaxAttributesPerTag sets the maximum number of attributes on a single
// HTML start tag.
func WithMaxAttributesPerTag(n int) Option {
	return func(c *builderConfig) {
		c.options.MaxAttributesPerTag = n
	}
}

// WithMaxCSSRules sets the maximum number of CSS rules/selectors processed per
// document.
func WithMaxCSSRules(n int) Option {
	return func(c *builderConfig) {
		c.options.MaxCSSRules = n
	}
}

// WithMaxCSSDeclarations sets the maximum number of CSS declarations processed
// per document.
func WithMaxCSSDeclarations(n int) Option {
	return func(c *builderConfig) {
		c.options.MaxCSSDeclarations = n
	}
}

func validateOptions(opts Options) error {
	checks := []struct {
		name string
		val  int
	}{
		{"MaxHTMLBytes", opts.MaxHTMLBytes},
		{"MaxOutputBytes", opts.MaxOutputBytes},
		{"MaxCSSBytes", opts.MaxCSSBytes},
		{"MaxLinkTags", opts.MaxLinkTags},
		{"MaxNestingDepth", opts.MaxNestingDepth},
		{"MaxElements", opts.MaxElements},
		{"MaxAttributesPerTag", opts.MaxAttributesPerTag},
		{"MaxCSSRules", opts.MaxCSSRules},
		{"MaxCSSDeclarations", opts.MaxCSSDeclarations},
	}
	for _, c := range checks {
		if c.val < 0 {
			return &Error{
				Kind:    ErrInvalidOption,
				Message: fmt.Sprintf("%s must not be negative", c.name),
			}
		}
	}
	if opts.LinkPolicy != LinkPolicyReject && opts.LinkPolicy != LinkPolicyIgnore {
		return &Error{
			Kind:    ErrInvalidOption,
			Message: fmt.Sprintf("unknown LinkPolicy %d", opts.LinkPolicy),
		}
	}
	return nil
}
