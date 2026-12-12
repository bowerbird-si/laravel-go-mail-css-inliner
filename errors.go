package mailcssinliner

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
)

const maxHrefPreview = 96

// Sentinel errors returned by [New], [FromCSSFiles], [Inliner.Inline], and
// [Inliner.InlineWithCSS]. Match them with [errors.Is].
var (
	// ErrHTMLTooLarge reports that the input HTML exceeded [Options.MaxHTMLBytes].
	ErrHTMLTooLarge = errors.New("mailcssinliner: html exceeds maximum size")
	// ErrOutputTooLarge reports that the inlined HTML output exceeded [Options.MaxOutputBytes]
	// or the combined selector-element-declaration work budget.
	ErrOutputTooLarge = errors.New("mailcssinliner: inlined html output exceeds maximum size")
	// ErrCSSTooLarge reports that combined CSS exceeded [Options.MaxCSSBytes].
	ErrCSSTooLarge = errors.New("mailcssinliner: css exceeds maximum size")
	// ErrTooManyStylesheetLinks reports that an HTML document exceeded [Options.MaxLinkTags].
	ErrTooManyStylesheetLinks = errors.New("mailcssinliner: too many stylesheet link tags")
	// ErrTooManyHTMLElements reports that an HTML document exceeded [Options.MaxElements].
	ErrTooManyHTMLElements = errors.New("mailcssinliner: too many html elements")
	// ErrTooManyTagAttributes reports that an HTML start tag exceeded [Options.MaxAttributesPerTag].
	ErrTooManyTagAttributes = errors.New("mailcssinliner: too many attributes on html tag")
	// ErrHTMLNestingTooDeep reports that HTML nesting exceeded [Options.MaxNestingDepth].
	ErrHTMLNestingTooDeep = errors.New("mailcssinliner: html nesting depth exceeded")
	// ErrTooManyCSSRules reports that CSS rules/selectors exceeded [Options.MaxCSSRules].
	ErrTooManyCSSRules = errors.New("mailcssinliner: too many css rules")
	// ErrTooManyCSSDeclarations reports that CSS declarations exceeded [Options.MaxCSSDeclarations].
	ErrTooManyCSSDeclarations = errors.New("mailcssinliner: too many css declarations")
	// ErrUnsafeCSSPropertyName reports a CSS declaration whose decoded property name
	// contains characters unsafe inside an HTML style attribute.
	ErrUnsafeCSSPropertyName = errors.New("mailcssinliner: unsafe css property name")
	// ErrRemoteStylesheetDisabled reports a remote or scheme-qualified stylesheet link
	// rejected because outbound stylesheet fetching is disabled by default.
	ErrRemoteStylesheetDisabled = errors.New("mailcssinliner: remote stylesheet fetching is disabled")
	// ErrDisallowedStylesheetPath reports a local stylesheet link rejected because no
	// allowed directories were configured, the path is unsafe, or the target is outside
	// configured allowed directories.
	ErrDisallowedStylesheetPath = errors.New("mailcssinliner: disallowed stylesheet path")
	// ErrInvalidConfigPath reports an invalid configured CSS file or directory path.
	ErrInvalidConfigPath = errors.New("mailcssinliner: invalid configuration path")
	// ErrInvalidOption reports an invalid option value passed to [New].
	ErrInvalidOption = errors.New("mailcssinliner: invalid option")
	// ErrLoader reports a failure returned by a custom [StylesheetLoader].
	ErrLoader = errors.New("mailcssinliner: stylesheet loader failed")
	// ErrInline reports a general HTML/CSS parsing or inlining failure.
	ErrInline = errors.New("mailcssinliner: css inlining failed")
)

// Error wraps a sentinel error with redacted, package-controlled diagnostic
// context. Error.Error renders only Kind and Message (never Cause text) so
// ordinary logging cannot disclose full filesystem paths, email bodies, CSS
// contents, or URL credentials and query strings. Callers that need to inspect
// the underlying cause programmatically can still match it through Unwrap with
// errors.Is and errors.As.
type Error struct {
	// Kind is the sentinel error classifying the failure (matched via errors.Is).
	Kind error
	// Message provides a short, redacted explanation controlled by this package.
	Message string
	// Cause is the optional underlying error (such as an OS I/O error), exposed
	// through Unwrap but omitted from Error.Error.
	Cause error
}

// Error implements the error interface using only Kind and redacted Message.
func (e *Error) Error() string {
	if e == nil {
		return "<nil>"
	}
	if e.Kind != nil && e.Message != "" {
		return fmt.Sprintf("%s: %s", e.Kind.Error(), e.Message)
	}
	if e.Kind != nil {
		return e.Kind.Error()
	}
	if e.Message != "" {
		return e.Message
	}
	return ErrInline.Error()
}

// Unwrap returns the sentinel kind and optional underlying cause so both
// errors.Is and errors.As match cleanly.
func (e *Error) Unwrap() []error {
	if e == nil {
		return nil
	}
	if e.Cause != nil && e.Kind != nil {
		return []error{e.Kind, e.Cause}
	}
	if e.Kind != nil {
		return []error{e.Kind}
	}
	if e.Cause != nil {
		return []error{e.Cause}
	}
	return nil
}

// LoaderError constructs an error wrapping [ErrLoader] for custom
// [StylesheetLoader] implementations, sanitizing href for safe logging.
func LoaderError(href string, cause error) error {
	return &Error{
		Kind:    ErrLoader,
		Message: fmt.Sprintf("stylesheet %q", sanitizeHref(href)),
		Cause:   cause,
	}
}

// sanitizeHref strips query strings, fragments, and URL userinfo, replaces
// control characters with spaces, and truncates long values so error messages
// never leak credentials, signed tokens, or unbounded untrusted strings.
func sanitizeHref(href string) string {
	trimmed := strings.TrimSpace(href)
	if idx := strings.IndexAny(trimmed, "?#"); idx >= 0 {
		trimmed = trimmed[:idx]
	}

	// Check protocol-relative // first and require a valid RFC 3986 scheme
	// before :// so a literal "://" inside a path cannot mask authority userinfo.
	redacted := trimmed
	if after, ok := strings.CutPrefix(trimmed, "//"); ok {
		redacted = "//" + redactAuthorityUserinfo(after)
	} else if schemeEnd := strings.Index(trimmed, "://"); schemeEnd > 0 && isValidScheme(trimmed[:schemeEnd]) {
		redacted = trimmed[:schemeEnd+3] + redactAuthorityUserinfo(trimmed[schemeEnd+3:])
	}

	var out strings.Builder
	count := 0
	truncated := false
	for _, r := range redacted {
		if count >= maxHrefPreview {
			truncated = true
			break
		}
		if unicode.IsControl(r) {
			out.WriteByte(' ')
		} else {
			out.WriteRune(r)
		}
		count++
	}
	if truncated {
		out.WriteString("...")
	}
	return out.String()
}

func redactAuthorityUserinfo(rest string) string {
	slash := strings.IndexByte(rest, '/')
	authority := rest
	pathPart := ""
	if slash >= 0 {
		authority = rest[:slash]
		pathPart = rest[slash:]
	}
	if at := strings.LastIndexByte(authority, '@'); at >= 0 {
		return "[redacted]@" + authority[at+1:] + pathPart
	}

	return rest
}

func isValidScheme(s string) bool {
	if s == "" {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if i == 0 {
			if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')) {
				return false
			}
			continue
		}
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '+' || c == '-' || c == '.') {
			return false
		}
	}
	return true
}
