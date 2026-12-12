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
	namespace string
	tag       string
	attrs     map[string]struct{}
}

type htmlInspection struct {
	doc               *html.Node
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
// collecting <link>, <style>, inline styles, and element signatures.
func inspectHTML(input string, opts Options) (*htmlInspection, error) {
	if err := prescanHTMLSyntax(input, opts.MaxElements, opts.MaxAttributesPerTag); err != nil {
		return nil, err
	}

	doc, err := html.Parse(strings.NewReader(input))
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

			tag := strings.ToLower(node.Data)
			attrSet := make(map[string]struct{}, len(node.Attr))
			var (
				relVal          string
				hasRel          bool
				hrefVal         string
				hasHref         bool
				styleVal        string
				hasStyle        bool
				cssInlineIgnore bool
				premailerIgnore bool
				origPremailer   *string
				mediaVal        string
				hasMedia        bool
			)
			for _, a := range node.Attr {
				key := strings.ToLower(a.Key)
				attrSet[key] = struct{}{}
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
					if !hasStyle {
						styleVal = a.Val
						hasStyle = true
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
					if strings.EqualFold(strings.TrimSpace(a.Val), "ignore") {
						premailerIgnore = true
					}
				case "media":
					if !hasMedia {
						mediaVal = a.Val
						hasMedia = true
					}
				case "pr-el-id":
					res.savedPremailerIDs = append(res.savedPremailerIDs, savedAttr{
						node:  node,
						value: a.Val,
					})
				}
			}

			res.elementSignatures = append(res.elementSignatures, elementSignature{
				namespace: node.Namespace,
				tag:       tag,
				attrs:     attrSet,
			})

			if hasStyle {
				res.inlineStyles = append(res.inlineStyles, styleVal)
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
			if tag == "style" {
				res.allStyleNodes[node] = struct{}{}
				cssText := collectTextChildren(node)
				mediaOK := !hasMedia || strings.TrimSpace(mediaVal) == "" || strings.EqualFold(strings.TrimSpace(mediaVal), "all")
				active := node.Namespace == "" && !cssInlineIgnore && !premailerIgnore && mediaOK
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
// every retained element matches an input element in document order and gained
// no HTML attribute other than "style".
func verifyInlinedOutput(outputHTML string, inputSignatures []elementSignature) error {
	doc, err := html.Parse(strings.NewReader(outputHTML))
	if err != nil {
		return &Error{
			Kind:    ErrInline,
			Message: "failed to verify serialized HTML output",
			Cause:   err,
		}
	}

	outputSignatures := make([]elementSignature, 0, len(inputSignatures))
	stack := []*html.Node{doc}
	for len(stack) > 0 {
		node := stack[len(stack)-1]
		stack = stack[:len(stack)-1]

		if node.Type == html.ElementNode {
			attrs := make(map[string]struct{}, len(node.Attr))
			for _, a := range node.Attr {
				attrs[strings.ToLower(a.Key)] = struct{}{}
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

	inIdx := 0
	for _, outSig := range outputSignatures {
		for inIdx < len(inputSignatures) &&
			(inputSignatures[inIdx].namespace != outSig.namespace || inputSignatures[inIdx].tag != outSig.tag) &&
			inputSignatures[inIdx].namespace == "" &&
			(inputSignatures[inIdx].tag == "style" || inputSignatures[inIdx].tag == "link") {
			inIdx++
		}
		if inIdx >= len(inputSignatures) {
			return &Error{
				Kind:    ErrInline,
				Message: "CSS inlining altered HTML element structure unexpectedly",
			}
		}
		inSig := inputSignatures[inIdx]
		if outSig.namespace != inSig.namespace || outSig.tag != inSig.tag {
			return &Error{
				Kind:    ErrInline,
				Message: "CSS inlining altered HTML element tag unexpectedly",
			}
		}
		for attr := range outSig.attrs {
			if attr != "style" {
				if _, existed := inSig.attrs[attr]; !existed {
					return &Error{
						Kind:    ErrInline,
						Message: "CSS inlining introduced an unexpected HTML attribute",
					}
				}
			}
		}
		inIdx++
	}

	for _, leftover := range inputSignatures[inIdx:] {
		if leftover.namespace != "" || (leftover.tag != "style" && leftover.tag != "link") {
			return &Error{
				Kind:    ErrInline,
				Message: "CSS inlining altered HTML element structure unexpectedly",
			}
		}
	}

	return nil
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
