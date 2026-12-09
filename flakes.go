package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
)

//go:embed flakes.json
var flakesJSON []byte

type flakeEntry struct {
	Name string `json:"name"`
	Desc string `json:"desc"`
	URL  string `json:"url"`
	Kind string `json:"kind"`
}

// loadFlakes reads the curated third-party list shipped with the binary.
func loadFlakes() ([]Item, error) {
	var raw []flakeEntry
	if err := json.Unmarshal(flakesJSON, &raw); err != nil {
		return nil, fmt.Errorf("parse flakes.json: %w", err)
	}
	items := make([]Item, 0, len(raw))
	for _, f := range raw {
		if f.Name == "" || f.URL == "" {
			continue
		}
		extra := []KV{}
		if f.Kind != "" {
			extra = append(extra, KV{"kind", f.Kind})
		}
		it := Item{
			Title:    f.Name,
			Desc:     f.Desc,
			Homepage: f.URL,
			Source:   f.URL,
			Extra:    extra,
			Commands: []Command{{"url", f.URL}},
		}
		it.prepare()
		items = append(items, it)
	}
	return items, nil
}
