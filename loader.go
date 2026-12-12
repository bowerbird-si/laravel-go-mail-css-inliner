package mailcssinliner

import (
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

func validateConfigPath(p, kind string) error {
	if p == "" {
		return &Error{
			Kind:    ErrInvalidConfigPath,
			Message: fmt.Sprintf("%s path must not be empty", kind),
		}
	}
	if strings.ContainsRune(p, '\x00') {
		return &Error{
			Kind:    ErrInvalidConfigPath,
			Message: fmt.Sprintf("%s path must not contain NUL bytes", kind),
		}
	}
	return nil
}

func configPathLabel(p, fallback string) string {
	base := filepath.Base(p)
	if base == "" || base == "." || base == string(filepath.Separator) {
		return fallback
	}
	return base
}

// openAllowedDir opens an explicitly configured directory as a held os.Root
// handle so subsequent <link rel="stylesheet"> opens stay confined to it.
func openAllowedDir(dir string) (*os.Root, error) {
	if err := validateConfigPath(dir, "allowed link directory"); err != nil {
		return nil, err
	}
	label := configPathLabel(dir, "<configured-dir>")
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, &Error{
			Kind:    ErrInvalidConfigPath,
			Message: fmt.Sprintf("allowed link directory %q", label),
			Cause:   err,
		}
	}
	return root, nil
}

// readConfiguredCSSFile opens an explicitly configured CSS file nonblockingly,
// verifies the opened descriptor is a regular file, reads within the remaining
// CSS byte budget, and checks valid UTF-8.
func readConfiguredCSSFile(p string, alreadyUsed, maxTotalBytes int) (string, error) {
	if err := validateConfigPath(p, "CSS file"); err != nil {
		return "", err
	}
	label := configPathLabel(p, "<configured-css>")

	f, err := os.OpenFile(p, os.O_RDONLY|openNonblockFlag, 0)
	if err != nil {
		return "", &Error{
			Kind:    ErrInvalidConfigPath,
			Message: fmt.Sprintf("CSS file %q", label),
			Cause:   err,
		}
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil {
		return "", &Error{
			Kind:    ErrInvalidConfigPath,
			Message: fmt.Sprintf("CSS file %q", label),
			Cause:   err,
		}
	}
	if !info.Mode().IsRegular() {
		return "", &Error{
			Kind:    ErrInvalidConfigPath,
			Message: fmt.Sprintf("CSS file %q is not a regular file", label),
		}
	}
	return readBoundedUTF8(f, label, alreadyUsed, maxTotalBytes, ErrInvalidConfigPath)
}

// resolveAllowedLink resolves a <link rel="stylesheet" href="..."> strictly
// inside held os.Root directories.
func resolveAllowedLink(href string, roots []*os.Root, alreadyUsed, maxTotalBytes int) (string, error) {
	if containsControlChar(href) {
		return "", &Error{
			Kind:    ErrDisallowedStylesheetPath,
			Message: fmt.Sprintf("href %q", sanitizeHref(href)),
		}
	}
	trimmed := strings.TrimSpace(href)
	if trimmed == "" {
		return "", &Error{
			Kind:    ErrDisallowedStylesheetPath,
			Message: fmt.Sprintf("href %q", sanitizeHref(href)),
		}
	}

	if isRemoteOrSchemeHref(trimmed) {
		return "", &Error{
			Kind:    ErrRemoteStylesheetDisabled,
			Message: fmt.Sprintf("href %q", sanitizeHref(trimmed)),
		}
	}

	if len(roots) == 0 {
		return "", &Error{
			Kind:    ErrDisallowedStylesheetPath,
			Message: fmt.Sprintf("href %q", sanitizeHref(trimmed)),
		}
	}

	relPath, ok := parseSafeRelativePath(trimmed)
	if !ok {
		return "", &Error{
			Kind:    ErrDisallowedStylesheetPath,
			Message: fmt.Sprintf("href %q", sanitizeHref(trimmed)),
		}
	}

	safeLabel := sanitizeHref(trimmed)
	for _, root := range roots {
		f, err := root.OpenFile(relPath, os.O_RDONLY|openNonblockFlag, 0)
		if err != nil {
			continue
		}
		info, statErr := f.Stat()
		if statErr != nil {
			_ = f.Close()
			continue
		}
		if !info.Mode().IsRegular() {
			_ = f.Close()
			return "", &Error{
				Kind:    ErrDisallowedStylesheetPath,
				Message: fmt.Sprintf("href %q is not a regular file", safeLabel),
			}
		}
		css, readErr := readBoundedUTF8(f, safeLabel, alreadyUsed, maxTotalBytes, ErrDisallowedStylesheetPath)
		_ = f.Close()
		return css, readErr
	}

	return "", &Error{
		Kind:    ErrDisallowedStylesheetPath,
		Message: fmt.Sprintf("href %q", safeLabel),
	}
}

func readBoundedUTF8(r io.Reader, label string, alreadyUsed, maxTotalBytes int, ioKind error) (string, error) {
	remaining := max(maxTotalBytes-alreadyUsed, 0)
	limit := int64(remaining) + 1
	data, err := io.ReadAll(io.LimitReader(r, limit))
	if err != nil {
		return "", &Error{
			Kind:    ioKind,
			Message: fmt.Sprintf("reading %q", label),
			Cause:   err,
		}
	}
	if len(data) > remaining {
		return "", &Error{
			Kind:    ErrCSSTooLarge,
			Message: fmt.Sprintf("CSS exceeded %d bytes", maxTotalBytes),
		}
	}
	if !utf8.Valid(data) {
		return "", &Error{
			Kind:    ioKind,
			Message: fmt.Sprintf("stylesheet %q is not valid UTF-8", label),
		}
	}
	return string(data), nil
}

// isRemoteOrSchemeHref reports whether href is protocol-relative ("//...") or
// starts with an RFC 3986 URI scheme ("http:", "https:", "file:", "data:", etc.).
func isRemoteOrSchemeHref(href string) bool {
	if strings.HasPrefix(href, "//") {
		return true
	}
	colon := strings.IndexByte(href, ':')
	if colon <= 0 {
		return false
	}
	scheme := href[:colon]
	if !isASCIIAlpha(scheme[0]) {
		return false
	}
	for i := 1; i < len(scheme); i++ {
		b := scheme[i]
		if !isASCIIAlpha(b) && !isASCIIDigit(b) && b != '+' && b != '-' && b != '.' {
			return false
		}
	}
	return true
}

// parseSafeRelativePath validates that href is a clean relative POSIX-style
// path without NUL bytes, control chars, backslashes, colons, leading slashes,
// or ".." segments.
func parseSafeRelativePath(href string) (string, bool) {
	if href == "" ||
		strings.ContainsRune(href, '\x00') ||
		strings.ContainsRune(href, '\\') ||
		strings.ContainsRune(href, ':') ||
		containsControlChar(href) ||
		strings.HasPrefix(href, "/") {
		return "", false
	}

	rawParts := strings.Split(href, "/")
	parts := make([]string, 0, len(rawParts))
	for _, seg := range rawParts {
		switch seg {
		case "", ".":
			continue
		case "..":
			return "", false
		default:
			parts = append(parts, seg)
		}
	}
	if len(parts) == 0 {
		return "", false
	}
	cleaned := path.Join(parts...)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return "", false
	}
	return cleaned, true
}

func containsControlChar(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func isASCIIDigit(b byte) bool {
	return b >= '0' && b <= '9'
}
