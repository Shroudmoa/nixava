package main

import (
	"strings"

	"golang.org/x/net/html"
)

// --- tiny HTML DOM helpers (no third-party query language) ---

func walk(n *html.Node, fn func(*html.Node)) {
	if n == nil {
		return
	}
	fn(n)
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		walk(c, fn)
	}
}

func findFirst(n *html.Node, pred func(*html.Node) bool) *html.Node {
	var found *html.Node
	walk(n, func(x *html.Node) {
		if found == nil && pred(x) {
			found = x
		}
	})
	return found
}

func findAll(n *html.Node, pred func(*html.Node) bool) []*html.Node {
	var out []*html.Node
	walk(n, func(x *html.Node) {
		if pred(x) {
			out = append(out, x)
		}
	})
	return out
}

func nodeText(n *html.Node) string {
	var sb strings.Builder
	walk(n, func(x *html.Node) {
		if x.Type == html.TextNode {
			sb.WriteString(x.Data)
		}
	})
	return sb.String()
}

func attr(n *html.Node, name string) string {
	for _, a := range n.Attr {
		if a.Key == name {
			return a.Val
		}
	}
	return ""
}

func hasClass(n *html.Node, class string) bool {
	for _, f := range strings.Fields(attr(n, "class")) {
		if f == class {
			return true
		}
	}
	return false
}

func isElem(n *html.Node, tag string) bool {
	return n != nil && n.Type == html.ElementNode && n.Data == tag
}

func nextElementSibling(n *html.Node) *html.Node {
	for s := n.NextSibling; s != nil; s = s.NextSibling {
		if s.Type == html.ElementNode {
			return s
		}
	}
	return nil
}

// --- option property helpers shared by the mdBook (home-manager) and
// nixos-render-docs (nix-darwin) layouts ---

const (
	propType       = "Type:"
	propDefault    = "Default:"
	propExample    = "Example:"
	propDeclaredBy = "Declared by:"
)

var knownProps = map[string]bool{
	propType:       true,
	propDefault:    true,
	propExample:    true,
	propDeclaredBy: true,
}

// propLabel returns the canonical property label when p is a property
// marker paragraph (an <em> or emphasis span holding e.g. "Type:").
func propLabel(p *html.Node) (string, bool) {
	em := findFirst(p, func(n *html.Node) bool {
		return isElem(n, "em")
	})
	if em == nil {
		return "", false
	}
	label := strings.TrimSpace(nodeText(em))
	return label, knownProps[label]
}

// propInline returns the value that follows the property label inside the
// same paragraph, excluding the label node itself.
func propInline(p *html.Node) string {
	em := findFirst(p, func(n *html.Node) bool {
		return isElem(n, "em") && knownProps[strings.TrimSpace(nodeText(n))]
	})
	if em == nil {
		return ""
	}
	skip := em
	if em.Parent != nil && isElem(em.Parent, "span") && hasClass(em.Parent, "emphasis") {
		skip = em.Parent
	}
	var sb strings.Builder
	for c := p.FirstChild; c != nil; c = c.NextSibling {
		if c == skip {
			continue
		}
		sb.WriteString(nodeText(c))
	}
	return strings.TrimSpace(sb.String())
}

// propDecls collects declaration URLs that follow a "Declared by" marker
// (a <ul> in mdBook, a <table class="simplelist"> in nixos-render-docs).
func propDecls(container *html.Node) []string {
	links := findAll(container, func(n *html.Node) bool {
		return isElem(n, "a") && attr(n, "href") != ""
	})
	out := make([]string, 0, len(links))
	for _, a := range links {
		out = append(out, attr(a, "href"))
	}
	return out
}

func cleanProp(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.TrimRight(s, "\n")
	return strings.TrimSpace(s)
}

// cleanCode keeps internal newlines/spacing of example/default code but
// trims the leading/trailing whitespace the HTML wraps it in.
func cleanCode(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.TrimSpace(s)
}

func optionSource(base, name string, decls []string) string {
	if len(decls) == 1 && decls[0] != "" {
		return decls[0]
	}
	return base + "#opt-" + urlPath(name)
}

func declaredByExtra(decls []string) []KV {
	if len(decls) == 0 {
		return nil
	}
	if len(decls) > 4 {
		decls = decls[:4]
	}
	out := make([]KV, 0, len(decls))
	for _, d := range decls {
		out = append(out, KV{"declared by", d})
	}
	return out
}
