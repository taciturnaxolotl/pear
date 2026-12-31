// Package dom holds the HTML tree helpers shared by the recipe extractors.
package dom

import (
	"slices"
	"strings"

	"golang.org/x/net/html"
)

func Attr(n *html.Node, key string) string {
	for _, attr := range n.Attr {
		if attr.Key == key {
			return attr.Val
		}
	}
	return ""
}

func HasClass(n *html.Node, class string) bool {
	return slices.Contains(strings.Fields(Attr(n, "class")), class)
}

// FindByClass returns the first node, in document order, with any of the classes.
func FindByClass(n *html.Node, classes ...string) *html.Node {
	for _, class := range classes {
		if HasClass(n, class) {
			return n
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if found := FindByClass(c, classes...); found != nil {
			return found
		}
	}
	return nil
}

// Text returns the text under n, trimming the edges of every nested element.
func Text(n *html.Node) string {
	if n.Type == html.TextNode {
		return n.Data
	}
	var sb strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		sb.WriteString(Text(c))
	}
	return strings.TrimSpace(sb.String())
}

// Meta returns the first non-empty <meta> content whose name or property is in names.
func Meta(n *html.Node, names ...string) string {
	if n.Type == html.ElementNode && n.Data == "meta" {
		if slices.Contains(names, Attr(n, "name")) || slices.Contains(names, Attr(n, "property")) {
			if content := Attr(n, "content"); content != "" {
				return content
			}
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if content := Meta(c, names...); content != "" {
			return content
		}
	}
	return ""
}
