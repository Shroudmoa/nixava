package main

import (
	"fmt"
	"io"
	"strings"

	"golang.org/x/net/html"
)

// nix-darwin renders its options with nixos-render-docs: a
// <dl class="variablelist"> of <dt>/<dd> pairs. Property markers look like
// <p><span class="emphasis"><em>Type:</em></span> boolean</p>.
const darwinDocBase = "https://nix-darwin.github.io/nix-darwin/manual/index.html"

func parseDarwin(r io.Reader) ([]Item, error) {
	doc, err := html.Parse(r)
	if err != nil {
		return nil, err
	}

	dl := findFirst(doc, func(n *html.Node) bool {
		return isElem(n, "dl") && hasClass(n, "variablelist")
	})
	if dl == nil {
		return nil, fmt.Errorf("darwin: no dl.variablelist (docs layout changed?)")
	}

	var items []Item
	for dt := dl.FirstChild; dt != nil; dt = dt.NextSibling {
		if !isElem(dt, "dt") {
			continue
		}
		dd := nextElementSibling(dt)
		if !isElem(dd, "dd") {
			continue
		}
		name := darwinOptionName(dt)
		if name == "" {
			continue
		}

		it := Item{Title: name}
		var desc []string
		var decls []string

		for c := dd.FirstChild; c != nil; c = c.NextSibling {
			if !isElem(c, "p") {
				continue
			}
			label, ok := propLabel(c)
			if !ok {
				if txt := strings.TrimSpace(nodeText(c)); txt != "" {
					desc = append(desc, txt)
				}
				continue
			}

			switch label {
			case propType:
				it.Type = cleanProp(propInline(c))
			case propDefault, propExample:
				val := propInline(c)
				var skip *html.Node
				if val == "" {
					if nx := nextElementSibling(c); isElem(nx, "pre") {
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
					c = skip
				}
			case propDeclaredBy:
				if nx := nextElementSibling(c); isElem(nx, "table") || isElem(nx, "ul") {
					decls = append(decls, propDecls(nx)...)
					c = nx
				}
			}
		}

		it.Desc = strings.Join(strings.Fields(strings.Join(desc, " ")), " ")
		it.Source = optionSource(darwinDocBase, name, decls)
		it.Extra = declaredByExtra(decls)
		it.Commands = []Command{{"snippet", optionSnippet(it)}}
		it.prepare()
		items = append(items, it)
	}

	if len(items) == 0 {
		return nil, fmt.Errorf("darwin: no options parsed")
	}
	return items, nil
}

func darwinOptionName(dt *html.Node) string {
	if code := findFirst(dt, func(n *html.Node) bool {
		return isElem(n, "code") && hasClass(n, "option")
	}); code != nil {
		return strings.TrimSpace(nodeText(code))
	}
	if term := findFirst(dt, func(n *html.Node) bool {
		return isElem(n, "span") && hasClass(n, "term")
	}); term != nil {
		return strings.TrimSpace(nodeText(term))
	}
	return strings.TrimSpace(nodeText(dt))
}
