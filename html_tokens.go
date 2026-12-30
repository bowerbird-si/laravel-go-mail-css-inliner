package mailcssinliner

import (
	"bytes"
	"strings"

	"golang.org/x/net/html"
)

// prepareHTML keeps the original markup except for tokens that x/net/html
// would discard or decode. Raw-text elements must pass through unchanged.
func prepareHTML(input string) string {
	z := html.NewTokenizer(strings.NewReader(input))
	var out strings.Builder
	var caption, pre, ignored bool
	start, offset := 0, 0
	for {
		kind := z.Next()
		if kind == html.ErrorToken {
			break
		}
		raw := z.Raw()
		end := offset + len(raw)
		switch kind {
		case html.CommentToken:
			if bytes.HasPrefix(raw, []byte("<!--")) && bytes.IndexByte(raw, '&') >= 0 {
				// Comment data is literal. Compensate for one decode by
				// the parser and one escape by the renderer.
				out.WriteString(input[start:offset])
				out.WriteString(strings.ReplaceAll(input[offset:end], "&", "&amp;"))
				start = end
			}
			pre = false
		case html.StartTagToken, html.SelfClosingTagToken, html.EndTagToken:
			name, _ := z.TagName()
			tag := string(name)
			open := kind != html.EndTagToken
			switch tag {
			case "caption":
				caption = open
			case "th", "td", "tr", "tbody", "thead", "tfoot", "table", "colgroup", "col":
				if caption && open && tag == "th" {
					// Treat th like td so the parser creates the header cell.
					out.WriteString(input[start:offset])
					out.WriteString("</caption>")
					start = offset
				}
				caption = false
			}
			switch tag {
			case "pre", "listing":
				pre, ignored = open, false
			case "td", "th", "tr", "tbody", "thead", "tfoot", "col", "caption", "colgroup":
				ignored = pre
			default:
				pre = false
			}
		default:
			if pre && ignored && kind == html.TextToken && (raw[0] == '\n' || raw[0] == '\r') {
				// Only the first token immediately after pre/listing can
				// lose its leading newline, not text after an ignored tag.
				out.WriteString(input[start:offset])
				out.WriteByte('\n')
				start = offset
			}
			pre = false
		}
		offset = end
	}
	if out.Len() == 0 {
		return input
	}
	out.WriteString(input[start:])
	return out.String()
}

// restoreComments removes the extra ampersand escaping in actual comments
// only. Attribute values, text, script and style contents stay serialized.
func restoreComments(output string) string {
	if !strings.Contains(output, "<!--") || !strings.Contains(output, "&amp;") {
		return output
	}
	z := html.NewTokenizer(strings.NewReader(output))
	var out strings.Builder
	start, offset := 0, 0
	for {
		kind := z.Next()
		if kind == html.ErrorToken {
			break
		}
		raw := z.Raw()
		if kind == html.CommentToken && bytes.HasPrefix(raw, []byte("<!--")) && bytes.Contains(raw, []byte("&amp;")) {
			out.WriteString(output[start:offset])
			out.WriteString(strings.ReplaceAll(string(raw), "&amp;", "&"))
			start = offset + len(raw)
		}
		offset += len(raw)
	}
	if start == 0 {
		return output
	}
	out.WriteString(output[start:])
	return out.String()
}
