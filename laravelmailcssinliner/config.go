// Provenance: ported from config/css-inliner.php and
// src/LaravelMailCssInlinerServiceProvider.php in
// fedeisas/laravel-mail-css-inliner 6.0.0 (MIT).

package laravelmailcssinliner

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"go.laravel.com/config"

	"github.com/bowerbird-si/laravel-go-mail-css-inliner"
)

// ErrInvalidConfig reports an invalid configuration value in [Config] or the
// MAIL_CSS_INLINER_* environment variables.
var ErrInvalidConfig = errors.New("laravelmailcssinliner: invalid configuration")

// Config controls CSS inlining for a Laravel for Go application.
//
// PHP equivalent: config/css-inliner.php (css-inliner.css-files, default []).
type Config struct {
	// CSSFiles lists trusted CSS file paths always included when inlining.
	// Read from MAIL_CSS_INLINER_CSS_FILES (comma-separated).
	// PHP equivalent: config('css-inliner.css-files'), default [].
	CSSFiles []string
	// CSS lists raw CSS strings always included after CSSFiles.
	CSS []string
	// AllowedLinkDirs lists directories under which relative
	// <link rel="stylesheet" href="..."> paths may resolve.
	// Read from MAIL_CSS_INLINER_ALLOWED_LINK_DIRS (comma-separated).
	// Default empty (local link resolution disabled).
	AllowedLinkDirs []string
	// Loader optionally replaces filesystem resolution for
	// <link rel="stylesheet"> tags.
	Loader mailcssinliner.StylesheetLoader
	// KeepStyleTags keeps original <style> tags in the output after inlining.
	// Read from MAIL_CSS_INLINER_KEEP_STYLE_TAGS (default true).
	KeepStyleTags bool
	// KeepLinkTags keeps inlined <link rel="stylesheet"> tags in the output.
	// Read from MAIL_CSS_INLINER_KEEP_LINK_TAGS (default false).
	KeepLinkTags bool
	// KeepClasses keeps class attributes on HTML elements.
	// Read from MAIL_CSS_INLINER_KEEP_CLASSES (default true).
	KeepClasses bool
	// KeepIDs keeps id attributes on HTML elements.
	// Read from MAIL_CSS_INLINER_KEEP_IDS (default true).
	KeepIDs bool
	// MinifyCSS omits spaces after colons and trailing semicolons in generated
	// style attributes. Read from MAIL_CSS_INLINER_MINIFY_CSS (default false).
	MinifyCSS bool
	// MaxHTMLBytes limits input HTML byte length.
	// Read from MAIL_CSS_INLINER_MAX_HTML_BYTES (default 2 MiB).
	MaxHTMLBytes int
	// MaxOutputBytes limits serialized output HTML byte length.
	// Read from MAIL_CSS_INLINER_MAX_OUTPUT_BYTES (default 4 MiB).
	MaxOutputBytes int
	// MaxCSSBytes limits combined external CSS byte length.
	// Read from MAIL_CSS_INLINER_MAX_CSS_BYTES (default 1 MiB).
	MaxCSSBytes int
	// MaxLinkTags limits <link rel="stylesheet"> tags per document.
	// Read from MAIL_CSS_INLINER_MAX_LINK_TAGS (default 32).
	MaxLinkTags int
	// MaxNestingDepth limits HTML element nesting depth.
	// Read from MAIL_CSS_INLINER_MAX_NESTING_DEPTH (default 128).
	MaxNestingDepth int
	// MaxElements limits total HTML elements per document.
	// Read from MAIL_CSS_INLINER_MAX_ELEMENTS (default 10,000).
	MaxElements int
	// MaxAttributesPerTag limits attributes per HTML start tag.
	// Read from MAIL_CSS_INLINER_MAX_ATTRIBUTES_PER_TAG (default 128).
	MaxAttributesPerTag int
	// MaxCSSRules limits CSS rules/selectors across all sources.
	// Read from MAIL_CSS_INLINER_MAX_CSS_RULES (default 2,000).
	MaxCSSRules int
	// MaxCSSDeclarations limits CSS declarations across all sources.
	// Read from MAIL_CSS_INLINER_MAX_CSS_DECLARATIONS (default 10,000).
	MaxCSSDeclarations int
	// LinkPolicy controls how <link rel="stylesheet"> tags are handled.
	// Read from MAIL_CSS_INLINER_LINK_POLICY ("reject" or "ignore", default "reject").
	LinkPolicy mailcssinliner.LinkPolicy
}

// DefaultConfig returns a [Config] populated with safe defaults matching PHP's
// empty css-files list and core resource limits.
func DefaultConfig() Config {
	opts := mailcssinliner.DefaultOptions()
	return Config{
		KeepStyleTags:       opts.KeepStyleTags,
		KeepLinkTags:        opts.KeepLinkTags,
		KeepClasses:         opts.KeepClasses,
		KeepIDs:             opts.KeepIDs,
		MinifyCSS:           opts.MinifyCSS,
		MaxHTMLBytes:        opts.MaxHTMLBytes,
		MaxOutputBytes:      opts.MaxOutputBytes,
		MaxCSSBytes:         opts.MaxCSSBytes,
		MaxLinkTags:         opts.MaxLinkTags,
		MaxNestingDepth:     opts.MaxNestingDepth,
		MaxElements:         opts.MaxElements,
		MaxAttributesPerTag: opts.MaxAttributesPerTag,
		MaxCSSRules:         opts.MaxCSSRules,
		MaxCSSDeclarations:  opts.MaxCSSDeclarations,
		LinkPolicy:          opts.LinkPolicy,
	}
}

// ConfigFromEnv loads [Config] from env, falling back to [DefaultConfig] for
// unset variables. Call [Config.Validate] or [Config.BuildInliner] to enforce
// numeric bounds and path invariants when using ConfigFromEnv directly.
func ConfigFromEnv(env *config.Env) (Config, error) {
	cfg := DefaultConfig()
	if env == nil {
		return cfg, nil
	}

	if raw, ok := env.Lookup("MAIL_CSS_INLINER_CSS_FILES"); ok {
		cfg.CSSFiles = splitCSV(raw)
	}
	if raw, ok := env.Lookup("MAIL_CSS_INLINER_ALLOWED_LINK_DIRS"); ok {
		cfg.AllowedLinkDirs = splitCSV(raw)
	}
	cfg.KeepStyleTags = env.Bool("MAIL_CSS_INLINER_KEEP_STYLE_TAGS", cfg.KeepStyleTags)
	cfg.KeepLinkTags = env.Bool("MAIL_CSS_INLINER_KEEP_LINK_TAGS", cfg.KeepLinkTags)
	cfg.KeepClasses = env.Bool("MAIL_CSS_INLINER_KEEP_CLASSES", cfg.KeepClasses)
	cfg.KeepIDs = env.Bool("MAIL_CSS_INLINER_KEEP_IDS", cfg.KeepIDs)
	cfg.MinifyCSS = env.Bool("MAIL_CSS_INLINER_MINIFY_CSS", cfg.MinifyCSS)
	cfg.MaxHTMLBytes = env.Int("MAIL_CSS_INLINER_MAX_HTML_BYTES", cfg.MaxHTMLBytes)
	cfg.MaxOutputBytes = env.Int("MAIL_CSS_INLINER_MAX_OUTPUT_BYTES", cfg.MaxOutputBytes)
	cfg.MaxCSSBytes = env.Int("MAIL_CSS_INLINER_MAX_CSS_BYTES", cfg.MaxCSSBytes)
	cfg.MaxLinkTags = env.Int("MAIL_CSS_INLINER_MAX_LINK_TAGS", cfg.MaxLinkTags)
	cfg.MaxNestingDepth = env.Int("MAIL_CSS_INLINER_MAX_NESTING_DEPTH", cfg.MaxNestingDepth)
	cfg.MaxElements = env.Int("MAIL_CSS_INLINER_MAX_ELEMENTS", cfg.MaxElements)
	cfg.MaxAttributesPerTag = env.Int("MAIL_CSS_INLINER_MAX_ATTRIBUTES_PER_TAG", cfg.MaxAttributesPerTag)
	cfg.MaxCSSRules = env.Int("MAIL_CSS_INLINER_MAX_CSS_RULES", cfg.MaxCSSRules)
	cfg.MaxCSSDeclarations = env.Int("MAIL_CSS_INLINER_MAX_CSS_DECLARATIONS", cfg.MaxCSSDeclarations)

	if raw, ok := env.Lookup("MAIL_CSS_INLINER_LINK_POLICY"); ok {
		switch strings.ToLower(strings.TrimSpace(raw)) {
		case "reject":
			cfg.LinkPolicy = mailcssinliner.LinkPolicyReject
		case "ignore":
			cfg.LinkPolicy = mailcssinliner.LinkPolicyIgnore
		default:
			return Config{}, fmt.Errorf("%w: MAIL_CSS_INLINER_LINK_POLICY must be \"reject\" or \"ignore\", got %q", ErrInvalidConfig, raw)
		}
	}

	if err := env.Err(); err != nil {
		return Config{}, fmt.Errorf("%w: %w", ErrInvalidConfig, err)
	}
	return cfg, nil
}

// Validate checks that resource bounds are positive and configured paths are
// non-empty without NUL bytes.
func (c Config) Validate() error {
	positive := []struct {
		name string
		val  int
	}{
		{"MAIL_CSS_INLINER_MAX_HTML_BYTES", c.MaxHTMLBytes},
		{"MAIL_CSS_INLINER_MAX_OUTPUT_BYTES", c.MaxOutputBytes},
		{"MAIL_CSS_INLINER_MAX_CSS_BYTES", c.MaxCSSBytes},
		{"MAIL_CSS_INLINER_MAX_NESTING_DEPTH", c.MaxNestingDepth},
		{"MAIL_CSS_INLINER_MAX_ELEMENTS", c.MaxElements},
		{"MAIL_CSS_INLINER_MAX_ATTRIBUTES_PER_TAG", c.MaxAttributesPerTag},
		{"MAIL_CSS_INLINER_MAX_CSS_RULES", c.MaxCSSRules},
		{"MAIL_CSS_INLINER_MAX_CSS_DECLARATIONS", c.MaxCSSDeclarations},
	}
	for _, item := range positive {
		if item.val <= 0 {
			return fmt.Errorf("%w: %s must be greater than zero", ErrInvalidConfig, item.name)
		}
	}
	if c.MaxLinkTags < 0 {
		return fmt.Errorf("%w: MAIL_CSS_INLINER_MAX_LINK_TAGS must not be negative", ErrInvalidConfig)
	}
	if c.LinkPolicy != mailcssinliner.LinkPolicyReject && c.LinkPolicy != mailcssinliner.LinkPolicyIgnore {
		return fmt.Errorf("%w: unknown link policy %d", ErrInvalidConfig, c.LinkPolicy)
	}
	for _, p := range c.CSSFiles {
		if strings.TrimSpace(p) == "" || strings.ContainsRune(p, '\x00') {
			return fmt.Errorf("%w: configured CSS file path must be non-empty and contain no NUL bytes", ErrInvalidConfig)
		}
	}
	for _, dir := range c.AllowedLinkDirs {
		if strings.TrimSpace(dir) == "" || strings.ContainsRune(dir, '\x00') {
			return fmt.Errorf("%w: configured allowed link directory must be non-empty and contain no NUL bytes", ErrInvalidConfig)
		}
	}
	return nil
}

// BuildInliner validates c and builds a core [*mailcssinliner.Inliner].
func (c Config) BuildInliner() (*mailcssinliner.Inliner, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	opts := []mailcssinliner.Option{
		mailcssinliner.WithKeepStyleTags(c.KeepStyleTags),
		mailcssinliner.WithKeepLinkTags(c.KeepLinkTags),
		mailcssinliner.WithKeepClasses(c.KeepClasses),
		mailcssinliner.WithKeepIDs(c.KeepIDs),
		mailcssinliner.WithMinifyCSS(c.MinifyCSS),
		mailcssinliner.WithMaxHTMLBytes(c.MaxHTMLBytes),
		mailcssinliner.WithMaxOutputBytes(c.MaxOutputBytes),
		mailcssinliner.WithMaxCSSBytes(c.MaxCSSBytes),
		mailcssinliner.WithMaxLinkTags(c.MaxLinkTags),
		mailcssinliner.WithMaxNestingDepth(c.MaxNestingDepth),
		mailcssinliner.WithMaxElements(c.MaxElements),
		mailcssinliner.WithMaxAttributesPerTag(c.MaxAttributesPerTag),
		mailcssinliner.WithMaxCSSRules(c.MaxCSSRules),
		mailcssinliner.WithMaxCSSDeclarations(c.MaxCSSDeclarations),
		mailcssinliner.WithLinkPolicy(c.LinkPolicy),
	}
	if len(c.CSSFiles) > 0 {
		opts = append(opts, mailcssinliner.WithCSSFiles(c.CSSFiles...))
	}
	for _, raw := range c.CSS {
		opts = append(opts, mailcssinliner.WithCSS(raw))
	}
	if len(c.AllowedLinkDirs) > 0 {
		opts = append(opts, mailcssinliner.WithAllowedLinkDirs(c.AllowedLinkDirs...))
	}
	if c.Loader != nil {
		opts = append(opts, mailcssinliner.WithStylesheetLoader(c.Loader))
	}
	return mailcssinliner.New(opts...)
}

// Clone returns a copy of c with independent slices.
func (c Config) Clone() Config {
	out := c
	out.CSSFiles = slices.Clone(c.CSSFiles)
	out.CSS = slices.Clone(c.CSS)
	out.AllowedLinkDirs = slices.Clone(c.AllowedLinkDirs)
	return out
}

// String summarizes c by counts without exposing filesystem paths or raw CSS.
func (c Config) String() string {
	return fmt.Sprintf(
		"Config{css_files:%d css:%d allowed_link_dirs:%d keep_style_tags:%t link_policy:%s}",
		len(c.CSSFiles), len(c.CSS), len(c.AllowedLinkDirs), c.KeepStyleTags, c.LinkPolicy,
	)
}

func splitCSV(raw string) []string {
	var out []string
	for part := range strings.SplitSeq(raw, ",") {
		trimmed := strings.TrimSpace(part)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
