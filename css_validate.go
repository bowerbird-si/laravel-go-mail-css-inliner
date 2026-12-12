package mailcssinliner

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxCSSAtRuleDepth  = 32
	maxSelectorBytes   = 512
	maxSelectorClauses = 24
)

type cssBudget struct {
	rules           int
	maxRules        int
	declarations    int
	maxDeclarations int
}

func newCSSBudget(maxRules, maxDeclarations int) *cssBudget {
	return &cssBudget{
		maxRules:        maxRules,
		maxDeclarations: maxDeclarations,
	}
}

func (b *cssBudget) chargeRules(count int) error {
	if count <= 0 {
		return nil
	}
	if b.rules > b.maxRules-count {
		b.rules = b.maxRules + 1
		return &Error{
			Kind:    ErrTooManyCSSRules,
			Message: fmt.Sprintf("exceeded limit of %d CSS rules", b.maxRules),
		}
	}
	b.rules += count
	return nil
}

func (b *cssBudget) chargeDeclaration() error {
	return b.chargeDeclarations(1)
}

func (b *cssBudget) chargeDeclarations(count int) error {
	if count <= 0 {
		return nil
	}
	if b.declarations > b.maxDeclarations-count {
		b.declarations = b.maxDeclarations + 1
		return &Error{
			Kind:    ErrTooManyCSSDeclarations,
			Message: fmt.Sprintf("exceeded limit of %d CSS declarations", b.maxDeclarations),
		}
	}
	b.declarations += count
	return nil
}

// isSafeCSSPropertyName reports whether a decoded CSS property name is safe to
// serialize inside a double-quoted HTML style="..." attribute.
//
// Rejects empty names, replacement characters (such as decoded \0 or invalid
// surrogate escapes), control characters, whitespace, and HTML/CSS framing
// delimiters.
func isSafeCSSPropertyName(name string) bool {
	if name == "" {
		return false
	}
	for _, r := range name {
		if r == utf8.RuneError || unicode.IsControl(r) || unicode.IsSpace(r) {
			return false
		}
		switch r {
		case '"', '\'', '<', '>', '&', '=', ';', ':', '\\', '/', '`', '{', '}', '(', ')', '[', ']':
			return false
		}
	}
	return true
}

// ---------------------------------------------------------------------------
// CSS Syntax Level 3 tokenizer with full backslash escape decoding (§4.3.7)
// ---------------------------------------------------------------------------

type cssTokenKind uint8

const (
	tokEOF cssTokenKind = iota
	tokWhitespace
	tokComment
	tokIdent
	tokAtKeyword
	tokFunction
	tokString
	tokURL
	tokDelim // single rune or punctuation: { } ( ) [ ] ; : , ! etc.
	tokOther // number, dimension, hash, cdo, cdc, etc.
)

type cssToken struct {
	kind    cssTokenKind
	raw     string
	decoded string // decoded value for tokIdent / tokAtKeyword / tokFunction
}

type cssLexer struct {
	src string
	pos int
}

func newCSSLexer(src string) *cssLexer {
	return &cssLexer{src: src}
}

func (l *cssLexer) next() cssToken {
	if l.pos >= len(l.src) {
		return cssToken{kind: tokEOF}
	}

	start := l.pos
	b := l.src[l.pos]

	// Comments: /* ... */
	if b == '/' && l.pos+1 < len(l.src) && l.src[l.pos+1] == '*' {
		l.pos += 2
		for l.pos+1 < len(l.src) {
			if l.src[l.pos] == '*' && l.src[l.pos+1] == '/' {
				l.pos += 2
				return cssToken{kind: tokComment, raw: l.src[start:l.pos]}
			}
			l.pos++
		}
		l.pos = len(l.src)
		return cssToken{kind: tokComment, raw: l.src[start:l.pos]}
	}

	// Whitespace: space, tab, LF, CR, FF.
	if isCSSWhitespace(b) {
		for l.pos < len(l.src) && isCSSWhitespace(l.src[l.pos]) {
			l.pos++
		}
		return cssToken{kind: tokWhitespace, raw: l.src[start:l.pos]}
	}

	// Strings: "..." or '...'
	if b == '"' || b == '\'' {
		l.consumeString(b)
		return cssToken{kind: tokString, raw: l.src[start:l.pos]}
	}

	// CDO <!-- and CDC -->
	if b == '<' && strings.HasPrefix(l.src[l.pos:], "<!--") {
		l.pos += 4
		return cssToken{kind: tokOther, raw: l.src[start:l.pos]}
	}
	if b == '-' && strings.HasPrefix(l.src[l.pos:], "-->") {
		l.pos += 3
		return cssToken{kind: tokOther, raw: l.src[start:l.pos]}
	}

	// At-keyword: @<ident>
	if b == '@' && l.startsIdentAt(l.pos+1) {
		l.pos++
		decoded := l.consumeIdent()
		return cssToken{kind: tokAtKeyword, raw: l.src[start:l.pos], decoded: decoded}
	}

	// Ident, Function, or unquoted url(...)
	if l.startsIdentAt(l.pos) {
		decoded := l.consumeIdent()
		if l.pos < len(l.src) && l.src[l.pos] == '(' {
			l.pos++
			if strings.EqualFold(decoded, "url") && l.isUnquotedURLBody() {
				l.consumeUnquotedURL()
				return cssToken{kind: tokURL, raw: l.src[start:l.pos], decoded: decoded}
			}
			return cssToken{kind: tokFunction, raw: l.src[start:l.pos], decoded: decoded}
		}
		return cssToken{kind: tokIdent, raw: l.src[start:l.pos], decoded: decoded}
	}

	// Hash token: #<name> (consume escapes inside hash too so delimiters aren't misread).
	if b == '#' && l.pos+1 < len(l.src) && l.isIdentCodePointOrEscapeAt(l.pos+1) {
		l.pos++
		_ = l.consumeIdent()
		return cssToken{kind: tokOther, raw: l.src[start:l.pos]}
	}

	// Single-rune delimiter / punctuation.
	_, size := utf8.DecodeRuneInString(l.src[l.pos:])
	if size <= 0 {
		size = 1
	}
	l.pos += size
	return cssToken{kind: tokDelim, raw: l.src[start:l.pos]}
}

func (l *cssLexer) consumeString(quote byte) {
	l.pos++ // skip opening quote
	for l.pos < len(l.src) {
		b := l.src[l.pos]
		if b == quote {
			l.pos++
			return
		}
		if b == '\n' || b == '\r' || b == '\f' {
			// Unescaped newline terminates a bad-string token without consuming newline.
			return
		}
		if b == '\\' {
			l.pos++
			if l.pos >= len(l.src) {
				return
			}
			if l.src[l.pos] == '\r' && l.pos+1 < len(l.src) && l.src[l.pos+1] == '\n' {
				l.pos += 2
			} else if isCSSNewline(l.src[l.pos]) {
				l.pos++
			} else {
				_ = l.consumeEscapeAfterBackslash()
			}
			continue
		}
		_, size := utf8.DecodeRuneInString(l.src[l.pos:])
		if size <= 0 {
			size = 1
		}
		l.pos += size
	}
}

func (l *cssLexer) isUnquotedURLBody() bool {
	i := l.pos
	for i < len(l.src) && isCSSWhitespace(l.src[i]) {
		i++
	}
	if i >= len(l.src) {
		return true
	}
	return l.src[i] != '"' && l.src[i] != '\''
}

func (l *cssLexer) consumeUnquotedURL() {
	for l.pos < len(l.src) {
		b := l.src[l.pos]
		if b == ')' {
			l.pos++
			return
		}
		if b == '\\' {
			l.pos++
			if l.pos < len(l.src) && !isCSSNewline(l.src[l.pos]) {
				_ = l.consumeEscapeAfterBackslash()
			}
			continue
		}
		_, size := utf8.DecodeRuneInString(l.src[l.pos:])
		if size <= 0 {
			size = 1
		}
		l.pos += size
	}
}

func (l *cssLexer) isValidEscapeAt(i int) bool {
	if i >= len(l.src) || l.src[i] != '\\' {
		return false
	}
	if i+1 >= len(l.src) {
		return true
	}
	return !isCSSNewline(l.src[i+1])
}

func (l *cssLexer) startsIdentAt(i int) bool {
	if i >= len(l.src) {
		return false
	}
	b := l.src[i]
	if b == '-' {
		if i+1 >= len(l.src) {
			return false
		}
		next := l.src[i+1]
		if next == '-' {
			return true
		}
		if isIdentStartByte(next) || next >= 0x80 {
			return true
		}
		return l.isValidEscapeAt(i + 1)
	}
	if isIdentStartByte(b) || b >= 0x80 {
		return true
	}
	return l.isValidEscapeAt(i)
}

func (l *cssLexer) isIdentCodePointOrEscapeAt(i int) bool {
	if i >= len(l.src) {
		return false
	}
	b := l.src[i]
	if isIdentByte(b) || b >= 0x80 {
		return true
	}
	return l.isValidEscapeAt(i)
}

func (l *cssLexer) consumeIdent() string {
	var decoded strings.Builder
	for l.pos < len(l.src) {
		b := l.src[l.pos]
		if isIdentByte(b) {
			decoded.WriteByte(b)
			l.pos++
			continue
		}
		if b >= 0x80 {
			r, size := utf8.DecodeRuneInString(l.src[l.pos:])
			decoded.WriteRune(r)
			l.pos += size
			continue
		}
		if l.isValidEscapeAt(l.pos) {
			l.pos++ // skip '\'
			decoded.WriteRune(l.consumeEscapeAfterBackslash())
			continue
		}
		break
	}
	return decoded.String()
}

// consumeEscapeAfterBackslash implements CSS Syntax Level 3 §4.3.7.
func (l *cssLexer) consumeEscapeAfterBackslash() rune {
	if l.pos >= len(l.src) {
		return utf8.RuneError
	}
	if isHexDigit(l.src[l.pos]) {
		var cp uint32
		digits := 0
		for l.pos < len(l.src) && digits < 6 && isHexDigit(l.src[l.pos]) {
			cp = cp*16 + hexValue(l.src[l.pos])
			l.pos++
			digits++
		}
		// Consume optional single CSS whitespace after hex escape (\r\n counts as one).
		if l.pos < len(l.src) && isCSSWhitespace(l.src[l.pos]) {
			if l.src[l.pos] == '\r' && l.pos+1 < len(l.src) && l.src[l.pos+1] == '\n' {
				l.pos += 2
			} else {
				l.pos++
			}
		}
		if cp == 0 || cp > 0x10FFFF || (cp >= 0xD800 && cp <= 0xDFFF) {
			return utf8.RuneError
		}
		return rune(cp)
	}
	r, size := utf8.DecodeRuneInString(l.src[l.pos:])
	if size <= 0 {
		l.pos++
		return utf8.RuneError
	}
	l.pos += size
	return r
}

func isCSSWhitespace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f'
}

func isCSSNewline(b byte) bool {
	return b == '\n' || b == '\r' || b == '\f'
}

func isIdentStartByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_'
}

func isIdentByte(b byte) bool {
	return isIdentStartByte(b) || (b >= '0' && b <= '9') || b == '-'
}

func isHexDigit(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')
}

func hexValue(b byte) uint32 {
	switch {
	case b >= '0' && b <= '9':
		return uint32(b - '0')
	case b >= 'a' && b <= 'f':
		return uint32(b-'a') + 10
	default:
		return uint32(b-'A') + 10
	}
}

func tokenizeCSS(src string) []cssToken {
	l := newCSSLexer(src)
	tokens := make([]cssToken, 0, 32)
	for {
		tok := l.next()
		if tok.kind == tokEOF {
			break
		}
		tokens = append(tokens, tok)
	}
	return tokens
}

// ---------------------------------------------------------------------------
// Stylesheet and inline-style validation + sanitized rule emission
// ---------------------------------------------------------------------------

type parsedDeclaration struct {
	property  string
	value     string
	important bool
}

type validatedRule struct {
	selectors []string
	decls     []parsedDeclaration
}

// validateCSSStylesheet validates all rules, nested @-rules, and declarations
// in css against budget, selector complexity, and safe property-name rules. It
// returns a sanitized stylesheet and the parsed top-level rules ready for
// expansion budgeting and inlining (excluding @-rules so original <style> tags
// remain authoritative for @media/@supports/@font-face).
func validateCSSStylesheet(css string, budget *cssBudget) (string, []validatedRule, error) {
	if css == "" {
		return "", nil, nil
	}
	tokens := tokenizeCSS(css)
	var sanitized strings.Builder
	var rules []validatedRule
	if err := validateRuleSequence(tokens, budget, 0, true, &sanitized, &rules); err != nil {
		return "", nil, err
	}
	return sanitized.String(), rules, nil
}

// validateInlineStyle validates every declaration inside an HTML style="..."
// attribute against budget and safe property-name rules, returning the parsed
// declarations.
func validateInlineStyle(style string, budget *cssBudget) ([]parsedDeclaration, error) {
	if strings.TrimSpace(style) == "" {
		return nil, nil
	}
	tokens := tokenizeCSS(style)
	return validateDeclarationBlock(tokens, budget, 0)
}

func validateRuleSequence(tokens []cssToken, budget *cssBudget, depth int, emitTopLevel bool, out *strings.Builder, rulesOut *[]validatedRule) error {
	if depth > maxCSSAtRuleDepth {
		return &Error{
			Kind:    ErrInline,
			Message: "CSS at-rule nesting depth exceeded limit",
		}
	}

	i := 0
	for i < len(tokens) {
		tok := tokens[i]
		if tok.kind == tokWhitespace || tok.kind == tokComment || (tok.kind == tokOther && (tok.raw == "<!--" || tok.raw == "-->")) {
			i++
			continue
		}

		// Collect prelude until top-level '{', ';', or '}'.
		preludeStart := i
		parenDepth := 0
		bracketDepth := 0
		termKind := ""
		for i < len(tokens) {
			t := tokens[i]
			switch {
			case t.kind == tokFunction || (t.kind == tokDelim && t.raw == "("):
				parenDepth++
			case t.kind == tokDelim && t.raw == ")":
				if parenDepth > 0 {
					parenDepth--
				}
			case t.kind == tokDelim && t.raw == "[":
				bracketDepth++
			case t.kind == tokDelim && t.raw == "]":
				if bracketDepth > 0 {
					bracketDepth--
				}
			case parenDepth == 0 && bracketDepth == 0 && t.kind == tokDelim && (t.raw == "{" || t.raw == ";" || t.raw == "}"):
				termKind = t.raw
			}
			if termKind != "" {
				break
			}
			i++
		}

		prelude := tokens[preludeStart:i]
		if termKind == "" {
			// Trailing tokens without block/semicolon at top level; if nested inside an @-rule
			// block (depth > 0), this could be a trailing declaration without ';'.
			if depth > 0 {
				if _, err := validateSingleDeclaration(prelude, budget); err != nil {
					return err
				}
			}
			break
		}

		if termKind == ";" || termKind == "}" {
			i++
			// Inside an @-rule block (depth > 0), statements terminated by ';' or '}' may be
			// declarations (e.g. @font-face or @page).
			if depth > 0 && !startsWithAtKeyword(prelude) {
				if _, err := validateSingleDeclaration(prelude, budget); err != nil {
					return err
				}
			}
			continue
		}

		// termKind == "{": consume balanced block tokens.
		i++ // skip '{'
		blockStart := i
		braceDepth := 1
		for i < len(tokens) && braceDepth > 0 {
			if tokens[i].kind == tokDelim {
				if tokens[i].raw == "{" {
					braceDepth++
				} else if tokens[i].raw == "}" {
					braceDepth--
					if braceDepth == 0 {
						break
					}
				}
			}
			i++
		}
		block := tokens[blockStart:i]
		if i < len(tokens) && tokens[i].kind == tokDelim && tokens[i].raw == "}" {
			i++ // skip matching '}'
		}

		if startsWithAtKeyword(prelude) {
			if err := validateRuleSequence(block, budget, depth+1, false, nil, nil); err != nil {
				return err
			}
			continue
		}

		sel := renderPrelude(prelude)
		indivSelectors, err := validateAndSplitSelectors(prelude, sel)
		if err != nil {
			return err
		}
		selectorCount := max(countSelectors(prelude), len(indivSelectors))
		if err := budget.chargeRules(selectorCount); err != nil {
			return err
		}

		decls, err := validateDeclarationBlock(block, budget, depth)
		if err != nil {
			return err
		}

		// Account for selector multiplication when one block applies across
		// multiple comma-separated selectors.
		if selectorCount > 1 && len(decls) > 0 {
			if err := budget.chargeDeclarations((selectorCount - 1) * len(decls)); err != nil {
				return err
			}
		}

		if emitTopLevel && out != nil && len(decls) > 0 && sel != "" {
			out.WriteString(sel)
			out.WriteString(" { ")
			for _, d := range decls {
				out.WriteString(d.property)
				out.WriteString(": ")
				out.WriteString(d.value)
				if d.important {
					out.WriteString(" !important")
				}
				out.WriteString("; ")
			}
			out.WriteString("}\n")
			if rulesOut != nil && len(indivSelectors) > 0 {
				*rulesOut = append(*rulesOut, validatedRule{
					selectors: indivSelectors,
					decls:     decls,
				})
			}
		}
	}

	return nil
}

func validateDeclarationBlock(tokens []cssToken, budget *cssBudget, depth int) ([]parsedDeclaration, error) {
	if depth > maxCSSAtRuleDepth {
		return nil, &Error{
			Kind:    ErrInline,
			Message: "CSS at-rule nesting depth exceeded limit",
		}
	}

	var decls []parsedDeclaration
	i := 0
	for i < len(tokens) {
		itemStart := i
		parenDepth := 0
		bracketDepth := 0
		term := ""
		for i < len(tokens) {
			t := tokens[i]
			switch {
			case t.kind == tokFunction || (t.kind == tokDelim && t.raw == "("):
				parenDepth++
			case t.kind == tokDelim && t.raw == ")":
				if parenDepth > 0 {
					parenDepth--
				}
			case t.kind == tokDelim && t.raw == "[":
				bracketDepth++
			case t.kind == tokDelim && t.raw == "]":
				if bracketDepth > 0 {
					bracketDepth--
				}
			case parenDepth == 0 && bracketDepth == 0 && t.kind == tokDelim && (t.raw == ";" || t.raw == "{"):
				term = t.raw
			}
			if term != "" {
				break
			}
			i++
		}

		item := tokens[itemStart:i]
		if term == "{" {
			i++ // skip '{'
			nestedStart := i
			braceDepth := 1
			for i < len(tokens) && braceDepth > 0 {
				if tokens[i].kind == tokDelim {
					if tokens[i].raw == "{" {
						braceDepth++
					} else if tokens[i].raw == "}" {
						braceDepth--
						if braceDepth == 0 {
							break
						}
					}
				}
				i++
			}
			nestedBlock := tokens[nestedStart:i]
			if i < len(tokens) && tokens[i].kind == tokDelim && tokens[i].raw == "}" {
				i++
			}

			// Nested @-rule or CSS nesting rule inside declaration block.
			if startsWithAtKeyword(item) {
				if err := validateRuleSequence(nestedBlock, budget, depth+1, false, nil, nil); err != nil {
					return nil, err
				}
			} else {
				if err := budget.chargeRules(countSelectors(item)); err != nil {
					return nil, err
				}
				if _, err := validateDeclarationBlock(nestedBlock, budget, depth+1); err != nil {
					return nil, err
				}
			}
			continue
		}

		if term == ";" {
			i++
		}

		decl, err := validateSingleDeclaration(item, budget)
		if err != nil {
			return nil, err
		}
		if decl != nil {
			decls = append(decls, *decl)
		}
	}

	return decls, nil
}

func validateSingleDeclaration(item []cssToken, budget *cssBudget) (*parsedDeclaration, error) {
	// Find first top-level ':'.
	colonIdx := -1
	parenDepth := 0
	bracketDepth := 0
	for idx, t := range item {
		switch {
		case t.kind == tokFunction || (t.kind == tokDelim && t.raw == "("):
			parenDepth++
		case t.kind == tokDelim && t.raw == ")":
			if parenDepth > 0 {
				parenDepth--
			}
		case t.kind == tokDelim && t.raw == "[":
			bracketDepth++
		case t.kind == tokDelim && t.raw == "]":
			if bracketDepth > 0 {
				bracketDepth--
			}
		case parenDepth == 0 && bracketDepth == 0 && t.kind == tokDelim && t.raw == ":":
			colonIdx = idx
		}
		if colonIdx >= 0 {
			break
		}
	}
	if colonIdx < 0 {
		return nil, nil
	}

	propTokens := significantTokens(item[:colonIdx])
	if len(propTokens) == 0 {
		return nil, nil
	}

	// Inspect every token before ':' for unsafe characters or unsafe decoded CSS escapes.
	for _, pt := range propTokens {
		if pt.kind == tokIdent {
			if !isSafeCSSPropertyName(pt.decoded) {
				return nil, &Error{
					Kind:    ErrUnsafeCSSPropertyName,
					Message: "CSS property name contains disallowed characters",
				}
			}
		} else if !isSafeCSSPropertyName(pt.raw) {
			return nil, &Error{
				Kind:    ErrUnsafeCSSPropertyName,
				Message: "CSS property name contains disallowed characters",
			}
		}
	}

	// Only a single CSS ident token forms a valid property name.
	if len(propTokens) != 1 || propTokens[0].kind != tokIdent {
		return nil, nil
	}

	propName := propTokens[0].decoded
	// CSS property names (other than custom properties "--*") are ASCII
	// case-insensitive. Canonicalize to lowercase so pre-transform output
	// budgeting and go-premailer use identical property keys.
	if !strings.HasPrefix(propName, "--") {
		propName = strings.ToLower(propName)
	}
	if err := budget.chargeDeclaration(); err != nil {
		return nil, err
	}

	valTokens := trimTokens(item[colonIdx+1:])
	if len(valTokens) == 0 {
		// Malformed empty declaration (such as `.broken { color: ; }`):
		// counted against budget and ignored cleanly without emitting.
		return nil, nil
	}

	// Check for trailing `!important` (case-insensitive, allowing optional whitespace/comments).
	important := false
	sigVal := significantTokenIndices(valTokens)
	if len(sigVal) >= 2 {
		last := valTokens[sigVal[len(sigVal)-1]]
		prev := valTokens[sigVal[len(sigVal)-2]]
		if prev.kind == tokDelim && prev.raw == "!" &&
			last.kind == tokIdent && strings.EqualFold(last.decoded, "important") {
			important = true
			valTokens = trimTokens(valTokens[:sigVal[len(sigVal)-2]])
		}
	}

	val := renderTokens(valTokens)
	if val == "" {
		return nil, nil
	}

	return &parsedDeclaration{
		property:  propName,
		value:     val,
		important: important,
	}, nil
}

func startsWithAtKeyword(tokens []cssToken) bool {
	for _, t := range tokens {
		if t.kind == tokWhitespace || t.kind == tokComment {
			continue
		}
		return t.kind == tokAtKeyword
	}
	return false
}

func countSelectors(prelude []cssToken) int {
	count := 0
	hasToken := false
	parenDepth := 0
	bracketDepth := 0
	for _, t := range prelude {
		if t.kind == tokWhitespace || t.kind == tokComment {
			continue
		}
		switch {
		case t.kind == tokFunction || (t.kind == tokDelim && t.raw == "("):
			parenDepth++
			hasToken = true
		case t.kind == tokDelim && t.raw == ")":
			if parenDepth > 0 {
				parenDepth--
			}
			hasToken = true
		case t.kind == tokDelim && t.raw == "[":
			bracketDepth++
			hasToken = true
		case t.kind == tokDelim && t.raw == "]":
			if bracketDepth > 0 {
				bracketDepth--
			}
			hasToken = true
		case parenDepth == 0 && bracketDepth == 0 && t.kind == tokDelim && t.raw == ",":
			if hasToken {
				count++
				hasToken = false
			}
		default:
			hasToken = true
		}
	}
	if hasToken {
		count++
	}
	if count == 0 {
		return 1
	}
	return count
}

func significantTokens(tokens []cssToken) []cssToken {
	out := make([]cssToken, 0, len(tokens))
	for _, t := range tokens {
		if t.kind == tokWhitespace || t.kind == tokComment {
			continue
		}
		out = append(out, t)
	}
	return out
}

func significantTokenIndices(tokens []cssToken) []int {
	out := make([]int, 0, len(tokens))
	for i, t := range tokens {
		if t.kind == tokWhitespace || t.kind == tokComment {
			continue
		}
		out = append(out, i)
	}
	return out
}

func trimTokens(tokens []cssToken) []cssToken {
	start := 0
	for start < len(tokens) && (tokens[start].kind == tokWhitespace || tokens[start].kind == tokComment) {
		start++
	}
	end := len(tokens)
	for end > start && (tokens[end-1].kind == tokWhitespace || tokens[end-1].kind == tokComment) {
		end--
	}
	return tokens[start:end]
}

func renderPrelude(tokens []cssToken) string {
	trimmed := trimTokens(tokens)
	var b strings.Builder
	for _, t := range trimmed {
		if t.kind == tokComment {
			continue
		}
		b.WriteString(t.raw)
	}
	return strings.TrimSpace(b.String())
}

func renderTokens(tokens []cssToken) string {
	var b strings.Builder
	for _, t := range tokens {
		if t.kind == tokComment {
			continue
		}
		b.WriteString(t.raw)
	}
	return strings.TrimSpace(b.String())
}

// validateAndSplitSelectors splits a selector prelude in the same comma-delimited
// manner as the underlying matcher and enforces per-selector byte length and
// clause complexity bounds.
func validateAndSplitSelectors(prelude []cssToken, rendered string) ([]string, error) {
	if rendered == "" {
		return nil, nil
	}
	parts := strings.Split(rendered, ",")
	out := make([]string, 0, len(parts))
	for _, rawPart := range parts {
		part := strings.TrimSpace(rawPart)
		if part == "" {
			continue
		}
		if len(part) > maxSelectorBytes {
			return nil, &Error{
				Kind:    ErrInline,
				Message: fmt.Sprintf("CSS selector exceeded %d bytes", maxSelectorBytes),
			}
		}
		if countSelectorClauses(part) > maxSelectorClauses {
			return nil, &Error{
				Kind:    ErrInline,
				Message: fmt.Sprintf("CSS selector exceeded %d selector clauses", maxSelectorClauses),
			}
		}
		// Reject selectors targeting go-premailer's internal element marker
		// attribute so untrusted CSS cannot match transient markers added
		// during transformation.
		if strings.Contains(strings.ToLower(part), "pr-el-id") {
			return nil, &Error{
				Kind:    ErrInline,
				Message: "CSS selector references reserved internal attribute",
			}
		}
		out = append(out, part)

	}
	return out, nil
}

func countSelectorClauses(sel string) int {
	clauses := 0
	inSpace := false
	inQuote := byte(0)
	for i := 0; i < len(sel); i++ {
		b := sel[i]
		if inQuote != 0 {
			if b == '\\' && i+1 < len(sel) {
				i++
				continue
			}
			if b == inQuote {
				inQuote = 0
			}
			continue
		}
		if b == '"' || b == '\'' {
			inQuote = b
			inSpace = false
			continue
		}
		if isCSSWhitespace(b) {
			if !inSpace {
				clauses++
				inSpace = true
			}
			continue
		}
		inSpace = false
		switch b {
		case '>', '+', '~', '.', '#', '[', ':':
			clauses++
		}
	}
	return clauses
}

// worstCaseFormattedDeclBytes returns the upper-bound HTML-escaped byte length
// of a declaration when serialized into an HTML style="..." attribute.
func worstCaseFormattedDeclBytes(d parsedDeclaration) int {
	// Property + ": " + escaped(value) + optional " !important" + "; ".
	n := len(d.property) + 4
	for i := range len(d.value) {
		switch d.value[i] {
		case '"', '\'', '&', '<', '>':
			n += 5 // e.g. &#34;, &amp;, &lt;, &gt;
		default:
			n++
		}
	}
	if d.important {
		n += len(" !important")
	}
	return n
}

// formatStyleDeclarations formats parsed declarations according to minify.
func formatStyleDeclarations(decls []parsedDeclaration, minify bool) string {
	if len(decls) == 0 {
		return ""
	}
	var b strings.Builder
	for i, d := range decls {
		if i > 0 {
			if minify {
				b.WriteByte(';')
			} else {
				b.WriteString("; ")
			}
		}
		b.WriteString(d.property)
		if minify {
			b.WriteByte(':')
		} else {
			b.WriteString(": ")
		}
		b.WriteString(d.value)
		if d.important {
			b.WriteString(" !important")
		}
	}
	if !minify {
		b.WriteByte(';')
	}
	return b.String()
}
