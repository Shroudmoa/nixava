package main

import (
	"sort"
	"strings"
)

// searchLocal filters and pages an already-built index. It returns the
// requested slice plus the total number of matches.
func searchLocal(all []Item, query string, from, size int) ([]Item, int) {
	if query == "" {
		return pageItems(all, from, size), len(all)
	}

	terms := strings.Fields(strings.ToLower(query))
	type scored struct {
		it    Item
		score int
	}
	hits := make([]scored, 0, len(all))
	for i := range all {
		all[i].prepare()
		score, ok := scoreMatch(&all[i], terms, query)
		if !ok {
			continue
		}
		hits = append(hits, scored{all[i], score})
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score > hits[j].score
		}
		return hits[i].it.Title < hits[j].it.Title
	})

	items := make([]Item, 0, size)
	for i := from; i < len(hits) && len(items) < size; i++ {
		items = append(items, hits[i].it)
	}
	return items, len(hits)
}

func pageItems(all []Item, from, size int) []Item {
	if from >= len(all) {
		return nil
	}
	end := from + size
	if end > len(all) {
		end = len(all)
	}
	return all[from:end]
}

func scoreMatch(it *Item, terms []string, query string) (int, bool) {
	hay := it.match
	for _, t := range terms {
		if !strings.Contains(hay, t) {
			return 0, false
		}
	}

	title := strings.ToLower(it.Title)
	q := strings.ToLower(strings.TrimSpace(query))
	score := 50
	switch {
	case title == q:
		score = 1000
	case strings.HasPrefix(title, q):
		score = 700
	case strings.Contains(title, q):
		score = 500
	default:
		for _, t := range terms {
			if strings.HasPrefix(title, t) {
				if 300 > score {
					score = 300
				}
				break
			}
		}
	}
	// Prefer shorter, more specific names when scores tie.
	score -= min(len(it.Title), 80) / 10
	return score, true
}
