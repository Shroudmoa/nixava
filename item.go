package main

import "strings"

// KV is a label/value row shown in the preview pane.
type KV struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// Command is an action offered for an item; Label is a hint, Value is
// what gets copied (or opened).
type Command struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// Item is the single normalized result shape every category produces.
type Item struct {
	Title    string    `json:"title"`
	Version  string    `json:"version,omitempty"`
	Desc     string    `json:"desc,omitempty"`
	Type     string    `json:"type,omitempty"`
	Default  string    `json:"default,omitempty"`
	Example  string    `json:"example,omitempty"`
	Programs []string  `json:"programs,omitempty"`
	License  string    `json:"license,omitempty"`
	Homepage string    `json:"homepage,omitempty"`
	Source   string    `json:"source,omitempty"`
	Extra    []KV      `json:"extra,omitempty"`
	Commands []Command `json:"commands,omitempty"`

	// match is a lowercased haystack used by client-side categories.
	// It is derived, never serialized.
	match string
}

func (it *Item) prepare() {
	if it.match != "" {
		return
	}
	var b []string
	b = append(b, it.Title, it.Desc, it.Type)
	b = append(b, it.Programs...)
	it.match = strings.ToLower(strings.Join(b, " "))
}
