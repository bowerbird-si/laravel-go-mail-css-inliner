package mailcssinliner

import (
	"testing"

	"golang.org/x/net/html"
)

func TestDedupStyleAttrsKeepsOnlyFirst(t *testing.T) {
	node := &html.Node{
		Type: html.ElementNode,
		Data: "p",
		Attr: []html.Attribute{
			{Key: "class", Val: "lead"},
			{Key: "style", Val: "color: green"},
			{Key: "STYLE", Val: "color: red"},
			{Key: "id", Val: "hero"},
		},
	}
	dedupStyleAttrs(node)
	if len(node.Attr) != 3 {
		t.Fatalf("expected 3 attributes after dedup, got %d: %+v", len(node.Attr), node.Attr)
	}
	if node.Attr[1].Key != "style" || node.Attr[1].Val != "color: green" {
		t.Fatalf("expected first style preserved, got %+v", node.Attr[1])
	}
}
