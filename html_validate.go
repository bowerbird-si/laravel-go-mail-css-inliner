package mailcssinliner

import (
	"bytes"
	"fmt"
	"strings"

	"golang.org/x/net/html"
)

type stylesheetLinkNode struct {
	node *html.Node
	href string
}

type styleBlockNode struct {
	node          *html.Node
	css           string
	active        bool
	origPremailer *string // nil if element originally had no data-premailer attribute
}

type savedAttr struct {
	node  *html.Node
	value string
}

type ignoredElementSnapshot struct {
	node     *html.Node
	hasStyle bool
	style    string
}

type elementSignature struct {
	node      *html.Node
	namespace string
	tag       string
	attrs     map[string]int
}

type htmlInspection struct {
	doc               *html.Node
	elements          []*html.Node
	elementCount      int
	stylesheetLinks   []stylesheetLinkNode
	styleBlocks       []styleBlockNode
	allStyleNodes     map[*html.Node]struct{}
	inlineStyles      []string
	inlineStyleNodes  map[*html.Node]string
	savedPremailerIDs []savedAttr
	ignoredElements   []ignoredElementSnapshot
	elementSignatures []elementSignature
}

// prescanHTMLSyntax performs a linear O(n) byte-level pre-scan before handing
// input to golang.org/x/net/html so oversized tag or attribute counts fail
// immediately without parser allocations.
func prescanHTMLSyntax(input string, maxElements, maxAttributesPerTag int) error {
	n := len(input)
	i := 0
	elementCount := 0

	for i < n {
		if input[i] != '<' {
			i++
			continue
		}
		// HTML5 comment: closes on <!-->, <!--->, -->, or --!>.
		if strings.HasPrefix(input[i:], "<!--") {
			body := input[i+4:]
			if strings.HasPrefix(body, ">") {
				i += 5
			} else if strings.HasPrefix(body, "->") {
				i += 6
			} else if endOffset := findHTML5CommentEnd(body); endOffset >= 0 {
				i = i + 4 + endOffset
			} else {
				break
			}
			continue
		}
		// Closing tag, declaration, or processing instruction (</, <!, <?).
		if i+1 >= n || !isASCIIAlpha(input[i+1]) {
			i++
			continue
		}

		nameStart := i + 1
		j := nameStart
		for j < n && (isASCIIAlpha(input[j]) || isASCIIDigit(input[j]) || input[j] == '-' || input[j] == ':' || input[j] == '_') {
			j++
		}
		tagName := input[nameStart:j]

		elementCount++
		if elementCount > maxElements {
			return &Error{
				Kind:    ErrTooManyHTMLElements,
				Message: fmt.Sprintf("exceeded limit of %d HTML elements", maxElements),
			}
		}

		// Scan attributes until unquoted '>'.
		attrCount := 0
		for j < n {
			for j < n && (isASCIIWhitespace(input[j]) || input[j] == '/') {
				j++
			}
			if j >= n {
				break
			}
			if input[j] == '>' {
				j++
				break
			}
			attrCount++
			if attrCount > maxAttributesPerTag {
				return &Error{
					Kind:    ErrTooManyTagAttributes,
					Message: fmt.Sprintf("exceeded limit of %d attributes per tag", maxAttributesPerTag),
				}
			}
			for j < n && !isASCIIWhitespace(input[j]) && input[j] != '=' && input[j] != '>' && input[j] != '/' {
				j++
			}
			for j < n && isASCIIWhitespace(input[j]) {
				j++
			}
			if j < n && input[j] == '=' {
				j++
				for j < n && isASCIIWhitespace(input[j]) {
					j++
				}
				if j < n && (input[j] == '"' || input[j] == '\'') {
					quote := input[j]
					j++
					for j < n && input[j] != quote {
						j++
					}
					if j < n {
						j++
					}
				} else {
					for j < n && !isASCIIWhitespace(input[j]) && input[j] != '>' {
						j++
					}
				}
			}
		}

		if isRawtextTag(tagName) {
			if closeEnd := findClosingTag(input, j, tagName); closeEnd >= 0 {
				i = closeEnd
			} else {
				break
			}
		} else {
			i = j
		}
	}

	return nil
}

func findHTML5CommentEnd(body string) int {
	for k := 0; k+2 < len(body); k++ {
		if body[k] == '-' && body[k+1] == '-' {
			if body[k+2] == '>' {
				return k + 3
			}
			if k+3 < len(body) && body[k+2] == '!' && body[k+3] == '>' {
				return k + 4
			}
		}
	}
	return -1
}

func isASCIIWhitespace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f'
}

func isRawtextTag(tag string) bool {
	return strings.EqualFold(tag, "script") ||
		strings.EqualFold(tag, "style") ||
		strings.EqualFold(tag, "textarea") ||
		strings.EqualFold(tag, "title") ||
		strings.EqualFold(tag, "xmp") ||
		strings.EqualFold(tag, "iframe") ||
		strings.EqualFold(tag, "noembed") ||
		strings.EqualFold(tag, "noframes") ||
		strings.EqualFold(tag, "plaintext")
}

func findClosingTag(input string, start int, tagName string) int {
	if strings.EqualFold(tagName, "plaintext") {
		return -1
	}
	tlen := len(tagName)
	for i := start; i+2+tlen <= len(input); i++ {
		if input[i] == '<' && input[i+1] == '/' && strings.EqualFold(input[i+2:i+2+tlen], tagName) {
			after := i + 2 + tlen
			if after < len(input) && (isASCIIWhitespace(input[after]) || input[after] == '>' || input[after] == '/') {
				end := after
				for end < len(input) && input[end] != '>' {
					end++
				}
				if end < len(input) {
					return end + 1
				}
				return end
			}
		}
	}
	return -1
}

// inspectHTML parses input with golang.org/x/net/html and walks the tree
// iteratively to enforce element, attribute, and nesting-depth bounds while
// collecting <link>, <style>, all inline style attributes, and element
// signatures. Duplicate style attributes on a single element are all collected
// for validation, then canonicalized to the first attribute per HTML5 rules.
func inspectHTML(input string, opts Options) (*htmlInspection, error) {
	if err := prescanHTMLSyntax(input, opts.MaxElements, opts.MaxAttributesPerTag); err != nil {
		return nil, err
	}

	doc, err := html.Parse(strings.NewReader(prepareHTML(input)))
	if err != nil {
		return nil, &Error{
			Kind:    ErrInline,
			Message: "failed to parse HTML document",
			Cause:   err,
		}
	}

	res := &htmlInspection{
		doc:              doc,
		allStyleNodes:    make(map[*html.Node]struct{}),
		inlineStyleNodes: make(map[*html.Node]string),
	}

	type stackEntry struct {
		node  *html.Node
		depth int
	}
	stack := []stackEntry{{node: doc, depth: 0}}

	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		node := cur.node

		if node.Type == html.ElementNode {
			if cur.depth > opts.MaxNestingDepth {
				return nil, &Error{
					Kind:    ErrHTMLNestingTooDeep,
					Message: fmt.Sprintf("exceeded limit of %d nesting levels", opts.MaxNestingDepth),
				}
			}
			res.elementCount++
			if res.elementCount > opts.MaxElements {
				return nil, &Error{
					Kind:    ErrTooManyHTMLElements,
					Message: fmt.Sprintf("exceeded limit of %d HTML elements", opts.MaxElements),
				}
			}
			if len(node.Attr) > opts.MaxAttributesPerTag {
				return nil, &Error{
					Kind:    ErrTooManyTagAttributes,
					Message: fmt.Sprintf("exceeded limit of %d attributes per tag", opts.MaxAttributesPerTag),
				}
			}

			res.elements = append(res.elements, node)
			tag := strings.ToLower(node.Data)
			attrCounts := make(map[string]int, len(node.Attr))
			var (
				relVal          string
				hasRel          bool
				hrefVal         string
				hasHref         bool
				styleVal        string
				hasStyle        bool
				dupStyleFound   bool
				cssInlineIgnore bool
				origPremailer   *string
			)
			for _, a := range node.Attr {
				key := strings.ToLower(a.Key)
				switch key {
				case "rel":
					if !hasRel {
						relVal = a.Val
						hasRel = true
					}
				case "href":
					if !hasHref {
						hrefVal = a.Val
						hasHref = true
					}
				case "style":
					// Record every style attribute value for validation so no
					// duplicate attribute can bypass CSS property validation.
					res.inlineStyles = append(res.inlineStyles, a.Val)
					if !hasStyle {
						styleVal = a.Val
						hasStyle = true
					} else {
						dupStyleFound = true
					}
				case "data-css-inline":
					if strings.EqualFold(strings.TrimSpace(a.Val), "ignore") {
						cssInlineIgnore = true
					}
				case "data-premailer":
					if origPremailer == nil {
						v := a.Val
						origPremailer = &v
					}
				case "pr-el-id":
					res.savedPremailerIDs = append(res.savedPremailerIDs, savedAttr{
						node:  node,
						value: a.Val,
					})
				}
				if key != "style" || attrCounts["style"] == 0 {
					attrCounts[key]++
				}
			}

			// Canonicalize duplicate style attributes to the first occurrence
			// (HTML5 §13.2.5.33) after all occurrences have been captured for
			// validation above.
			if dupStyleFound {
				dedupStyleAttrs(node)
			}

			res.elementSignatures = append(res.elementSignatures, elementSignature{
				node:      node,
				namespace: node.Namespace,
				tag:       tag,
				attrs:     attrCounts,
			})

			if hasStyle {
				res.inlineStyleNodes[node] = styleVal
			}

			if cssInlineIgnore && tag != "style" && tag != "link" {
				res.ignoredElements = append(res.ignoredElements, ignoredElementSnapshot{
					node:     node,
					hasStyle: hasStyle,
					style:    styleVal,
				})
			}

			// Collect HTML <link rel="stylesheet"> tags (exact lowercase match, matching PHP).
			if node.Namespace == "" && tag == "link" && hasRel && relVal == "stylesheet" && !cssInlineIgnore {
				href := ""
				if hasHref {
					href = hrefVal
				}
				res.stylesheetLinks = append(res.stylesheetLinks, stylesheetLinkNode{
					node: node,
					href: href,
				})
			}

			// Collect all HTML and SVG <style> blocks for unconditional CSS validation.
			// Active HTML <style> blocks inline regardless of media or data-premailer
			// attributes (matching PHP), honoring only data-css-inline="ignore".
			if tag == "style" {
				res.allStyleNodes[node] = struct{}{}
				cssText := collectTextChildren(node)
				active := node.Namespace == "" && !cssInlineIgnore
				res.styleBlocks = append(res.styleBlocks, styleBlockNode{
					node:          node,
					css:           cssText,
					active:        active,
					origPremailer: origPremailer,
				})
			}
		}

		// Push children in reverse order so popping visits nodes in document order.
		nextDepth := cur.depth
		if node.Type == html.ElementNode {
			nextDepth++
		}
		for c := node.LastChild; c != nil; c = c.PrevSibling {
			stack = append(stack, stackEntry{node: c, depth: nextDepth})
		}
	}

	return res, nil
}

func dedupStyleAttrs(node *html.Node) {
	seen := false
	dst := node.Attr[:0]
	for _, a := range node.Attr {
		if strings.EqualFold(a.Key, "style") {
			if seen {
				continue
			}
			seen = true
		}
		dst = append(dst, a)
	}
	node.Attr = dst
}

func collectTextChildren(n *html.Node) string {
	var b strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.TextNode {
			b.WriteString(c.Data)
		}
	}
	return b.String()
}

// verifyInlinedOutput reparses the serialized HTML output and verifies that
// every retained element matches the exact non-removed input elements 1-to-1 in
// document order, carries at most one style attribute, and gained no HTML
// attribute other than style.
func verifyInlinedOutput(outputHTML string, inputSignatures []elementSignature, removedNodes map[*html.Node]struct{}) error {
	doc, err := html.Parse(strings.NewReader(outputHTML))
	if err != nil {
		return &Error{
			Kind:    ErrInline,
			Message: "failed to verify serialized HTML output",
			Cause:   err,
		}
	}

	expected := make([]elementSignature, 0, len(inputSignatures))
	for _, sig := range inputSignatures {
		if _, removed := removedNodes[sig.node]; !removed {
			expected = append(expected, sig)
		}
	}

	outputSignatures := make([]elementSignature, 0, len(expected))
	stack := []*html.Node{doc}
	for len(stack) > 0 {
		node := stack[len(stack)-1]
		stack = stack[:len(stack)-1]

		if node.Type == html.ElementNode {
			attrs := make(map[string]int, len(node.Attr))
			for _, a := range node.Attr {
				attrs[strings.ToLower(a.Key)]++
			}
			outputSignatures = append(outputSignatures, elementSignature{
				namespace: node.Namespace,
				tag:       strings.ToLower(node.Data),
				attrs:     attrs,
			})
		}
		for c := node.LastChild; c != nil; c = c.PrevSibling {
			stack = append(stack, c)
		}
	}

	if len(outputSignatures) != len(expected) {
		return &Error{
			Kind:    ErrInline,
			Message: "CSS inlining altered HTML element structure unexpectedly",
		}
	}

	for i, outSig := range outputSignatures {
		inSig := expected[i]
		if outSig.namespace != inSig.namespace || outSig.tag != inSig.tag {
			return &Error{
				Kind:    ErrInline,
				Message: "CSS inlining altered HTML element tag unexpectedly",
			}
		}
		if outSig.attrs["style"] > 1 {
			return &Error{
				Kind:    ErrInline,
				Message: "CSS inlining produced duplicate style attributes",
			}
		}
		for attr, count := range outSig.attrs {
			if attr == "style" {
				continue
			}
			if count > inSig.attrs[attr] {
				return &Error{
					Kind:    ErrInline,
					Message: "CSS inlining introduced an unexpected HTML attribute",
				}
			}
		}
	}

	return nil
}

// countingWriter counts rendered bytes without allocating a buffer and aborts
// as soon as limit is exceeded.
type countingWriter struct {
	written  int
	limit    int
	exceeded bool
}

func (w *countingWriter) Write(p []byte) (int, error) {
	if len(p) > w.limit-w.written {
		w.exceeded = true
		return 0, &Error{
			Kind:    ErrOutputTooLarge,
			Message: fmt.Sprintf("inlined HTML exceeded %d bytes", w.limit),
		}
	}
	w.written += len(p)
	return len(p), nil
}

// boundedWriter enforces a hard output byte limit during html.Render.
type boundedWriter struct {
	buf      bytes.Buffer
	limit    int
	exceeded bool
}

func newBoundedWriter(initialHint, limit int) *boundedWriter {
	w := &boundedWriter{limit: limit}
	if initialHint > 0 {
		w.buf.Grow(min(initialHint, limit))
	}
	return w
}

func (w *boundedWriter) Write(p []byte) (int, error) {
	if len(p) > w.limit-w.buf.Len() {
		w.exceeded = true
		return 0, &Error{
			Kind:    ErrOutputTooLarge,
			Message: fmt.Sprintf("inlined HTML exceeded %d bytes", w.limit),
		}
	}
	return w.buf.Write(p)
}
