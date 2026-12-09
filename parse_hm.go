package main

import (
	"fmt"
	"io"
	"strings"

	"golang.org/x/net/html"
)

// Home Manager publishes its options as an mdBook single-page site
// (print.html). Each option is an <h2 id="opt-NAME"> heading followed by
// paragraphs, with <em>Type:</em>, <em>Default:</em>, <em>Example:</em>
// and <em>Declared by:</em> markers.
const hmDocBase = "https://nix-community.github.io/home-manager/print.html"

func parseHomeManager(r io.Reader) ([]Item, error) {
	doc, err := html.Parse(r)
	if err != nil {
		return nil, err
	}

	headings := findAll(doc, func(n *html.Node) bool {
		return isElem(n, "h2") && strings.HasPrefix(attr(n, "id"), "opt-")
	})
	if len(headings) == 0 {
		return nil, fmt.Errorf("home-manager: no opt- headings (docs layout changed?)")
	}

	items := make([]Item, 0, len(headings))
	for _, h := range headings {
		name := hmOptionName(h)
		if name == "" {
			continue
		}
		it := Item{Title: name}
		var desc []string
		var decls []string

		for s := h.NextSibling; s != nil; s = s.NextSibling {
			if s.Type != html.ElementNode {
				continue
			}
			if s.Data == "h1" || s.Data == "h2" {
				break
			}
			if s.Data != "p" {
				continue
			}

			label, ok := propLabel(s)
			if !ok {
				if txt := strings.TrimSpace(nodeText(s)); txt != "" {
					desc = append(desc, txt)
				}
				continue
			}

			switch label {
			case propType:
				it.Type = cleanProp(propInline(s))
			case propDefault, propExample:
				val := propInline(s)
				var skip *html.Node
				if val == "" {
					if nx := nextElementSibling(s); isElem(nx, "pre") {
						val = cleanCode(nodeText(nx))
						skip = nx
					}
				}
				if label == propDefault {
					it.Default = val
				} else {
					it.Example = val
				}
				if skip != nil {
					s = skip
				}
			case propDeclaredBy:
				if nx := nextElementSibling(s); isElem(nx, "ul") || isElem(nx, "table") {
					decls = append(decls, propDecls(nx)...)
					s = nx
				}
			}
		}

		it.Desc = strings.Join(strings.Fields(strings.Join(desc, " ")), " ")
		it.Source = optionSource(hmDocBase, name, decls)
		it.Extra = declaredByExtra(decls)
		it.Commands = []Command{{"snippet", optionSnippet(it)}}
		it.prepare()
		items = append(items, it)
	}
	return items, nil
}

func hmOptionName(h *html.Node) string {
	id := strings.TrimPrefix(attr(h, "id"), "opt-")
	text := strings.TrimSpace(nodeText(h))
	// The heading text renders markdown, so `__x__` would lose its
	// underscores; the id keeps them verbatim.
	if strings.Contains(id, "__") {
		return id
	}
	if text != "" {
		return text
	}
	return id
}
