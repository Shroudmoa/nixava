package main

import (
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func keyMsg(s string) tea.KeyMsg {
	switch s {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEscape}
	case "tab":
		return tea.KeyMsg{Type: tea.KeyTab}
	case "shift+tab":
		return tea.KeyMsg{Type: tea.KeyShiftTab}
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	case "up":
		return tea.KeyMsg{Type: tea.KeyUp}
	case "left":
		return tea.KeyMsg{Type: tea.KeyLeft}
	case "right":
		return tea.KeyMsg{Type: tea.KeyRight}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

// press feeds keys to the model without running the returned commands, so
// no network, index build or clipboard work happens.
func press(m model, keys ...string) model {
	for _, k := range keys {
		next, _ := m.Update(keyMsg(k))
		m = next.(model)
	}
	return m
}

func browseModel(query string) model {
	m := newModel("unstable", query)
	m.width, m.height = 100, 30
	m.category = CatFlakes
	m.state = stateResults
	m.input.Blur()
	return m
}

func TestStartupFocusAndEscape(t *testing.T) {
	m := newModel("unstable", "")
	if m.state != stateInput || !m.input.Focused() {
		t.Fatalf("expected focused search, state=%v", m.state)
	}
	_, cmd := m.Update(keyMsg("esc"))
	if cmd == nil {
		t.Fatal("esc on empty query should quit")
	}
}

func TestCategoryShortcuts(t *testing.T) {
	m := newModel("unstable", "")
	m.state = stateResults
	m.input.Blur()
	for i, want := range []Category{CatPackages, CatOptions, CatWiki, CatHomeManager, CatDarwin, CatFlakes} {
		m = press(m, string(rune('1'+i)))
		if m.category != want {
			t.Fatalf("key %d: got category %v, want %v", i+1, m.category, want)
		}
	}
}

func TestDigitsTypeInSearch(t *testing.T) {
	m := press(newModel("unstable", ""), "1", "2")
	if m.category != CatPackages {
		t.Fatalf("digits should type in the search box, not switch category (got %v)", m.category)
	}
	if m.query() != "12" {
		t.Fatalf("query: %q", m.query())
	}
}

func TestTabCyclesCategories(t *testing.T) {
	m := browseModel("")
	m = press(m, "tab")
	if m.category != CatPackages {
		t.Fatalf("tab from flakes should wrap to packages: got %v", m.category)
	}
	m = press(m, "tab")
	if m.category != CatOptions {
		t.Fatalf("tab: got %v", m.category)
	}
	m = press(m, "shift+tab")
	if m.category != CatPackages {
		t.Fatalf("shift+tab: got %v", m.category)
	}
	m = press(m, "shift+tab")
	if m.category != CatFlakes {
		t.Fatalf("shift+tab should wrap to the last category: got %v", m.category)
	}
}

func TestTypingUpdatesQueryAndEscClears(t *testing.T) {
	m := newModel("unstable", "")
	m = press(m, "n", "g", "i", "n", "x")
	if m.query() != "nginx" {
		t.Fatalf("query: %q", m.query())
	}
	m = press(m, "esc")
	if m.query() != "" || m.input.Value() != "" {
		t.Fatalf("esc should clear: query=%q input=%q", m.query(), m.input.Value())
	}
	if m.state != stateInput {
		t.Fatalf("esc with text should stay in search, got %v", m.state)
	}
}

func TestEscInBrowseClearsLoadedResults(t *testing.T) {
	m := browseModel("git")
	rs := m.rs(CatFlakes)
	rs.items = []Item{{Title: "sops-nix"}}
	rs.total = 1
	rs.loaded = true
	gen := m.gen[CatFlakes]

	m.state = stateInput
	m.input.Focus()
	m = press(m, "esc")
	if m.query() != "" {
		t.Fatalf("query not cleared: %q", m.query())
	}
	if len(m.rs(CatFlakes).items) != 0 {
		t.Fatalf("results not cleared: %+v", m.rs(CatFlakes).items)
	}
	if m.gen[CatFlakes] <= gen {
		t.Fatal("generation not bumped after clearing")
	}
}

func TestStaleSearchResponseDropped(t *testing.T) {
	m := newModel("unstable", "a")
	gen := m.nextGen(CatPackages)
	fresh := m.nextGen(CatPackages) // a newer request supersedes gen

	next, _ := m.Update(searchMsg{cat: CatPackages, gen: gen, items: []Item{{Title: "old"}}, total: 1})
	m = next.(model)
	if n := len(m.rs(CatPackages).items); n != 0 {
		t.Fatalf("stale response applied (%d items)", n)
	}

	next, _ = m.Update(searchMsg{cat: CatPackages, gen: fresh, items: []Item{{Title: "new"}}, total: 1, elapsed: 5 * time.Millisecond})
	m = next.(model)
	rs := m.rs(CatPackages)
	if len(rs.items) != 1 || rs.items[0].Title != "new" {
		t.Fatalf("fresh response dropped: %+v", rs.items)
	}
	if m.state != stateResults || rs.expanded != 0 {
		t.Fatalf("first response should open results: state=%v expanded=%d", m.state, rs.expanded)
	}
}

func TestSearchAppendsPages(t *testing.T) {
	m := newModel("unstable", "hello")
	gen := m.nextGen(CatPackages)

	next, _ := m.Update(searchMsg{cat: CatPackages, gen: gen, items: []Item{{Title: "a"}, {Title: "b"}}, total: 4})
	m = next.(model)
	if n := len(m.rs(CatPackages).items); n != 2 {
		t.Fatalf("first page: %d", n)
	}

	next, _ = m.Update(searchMsg{cat: CatPackages, gen: gen, items: []Item{{Title: "c"}, {Title: "d"}}, total: 4, append: true})
	m = next.(model)
	if n := len(m.rs(CatPackages).items); n != 4 {
		t.Fatalf("after append: %d", n)
	}
}

func TestCategoryStateIsPreserved(t *testing.T) {
	m := browseModel("")
	rs := m.rs(CatFlakes)
	rs.items = []Item{{Title: "sops-nix"}}
	rs.total = 1
	rs.loaded = true

	m = press(m, "1") // packages
	if m.category != CatPackages {
		t.Fatalf("category: %v", m.category)
	}
	m = press(m, "6") // back to flakes
	if m.category != CatFlakes {
		t.Fatalf("category: %v", m.category)
	}
	if got := m.rs(CatFlakes).items; len(got) != 1 || got[0].Title != "sops-nix" {
		t.Fatalf("flakes results lost across category switch: %+v", got)
	}
}

func TestCursorClampedAndScrolled(t *testing.T) {
	m := browseModel("")
	rs := m.rs(CatFlakes)
	rs.items = []Item{{Title: "a"}, {Title: "b"}, {Title: "c"}}
	rs.total = 3

	m = press(m, "j", "j", "j", "j", "j")
	if rs.cursor != 2 {
		t.Fatalf("cursor: %d", rs.cursor)
	}
	m = press(m, "k", "k", "k")
	if rs.cursor != 0 || rs.scroll != 0 {
		t.Fatalf("cursor=%d scroll=%d", rs.cursor, rs.scroll)
	}
}

func TestExpandAndPin(t *testing.T) {
	m := browseModel("")
	rs := m.rs(CatFlakes)
	rs.items = []Item{{Title: "a"}, {Title: "b"}}
	rs.total = 2
	rs.expanded = 0

	m = press(m, "enter")
	if rs.expanded != -1 {
		t.Fatalf("enter should collapse, expanded=%d", rs.expanded)
	}
	m = press(m, "enter")
	if rs.expanded != 0 {
		t.Fatalf("enter should expand, expanded=%d", rs.expanded)
	}

	m = press(m, " ")
	if !rs.pinned[0] {
		t.Fatal("space should pin the cursor row")
	}
	m = press(m, " ")
	if rs.pinned[0] {
		t.Fatal("space should unpin")
	}
}

func TestHelpToggles(t *testing.T) {
	m := browseModel("")
	m = press(m, "?")
	if m.state != stateHelp {
		t.Fatalf("state: %v", m.state)
	}
	m = press(m, "?")
	if m.state != stateResults {
		t.Fatalf("state after toggle: %v", m.state)
	}
}

func TestQuitFromBrowse(t *testing.T) {
	_, cmd := browseModel("").Update(keyMsg("q"))
	if cmd == nil {
		t.Fatal("q in results should quit")
	}
}

func TestChannelSwitch(t *testing.T) {
	m := newModel("unstable", "nginx")
	m.width, m.height = 100, 30
	m.altChannel = "24.11"

	m = press(m, "up")
	if m.state != stateChannel {
		t.Fatalf("up should open channel mode, state=%v", m.state)
	}

	rs := m.rs(CatPackages)
	rs.items = []Item{{Title: "stale"}}
	gen := m.gen[CatPackages]

	next, cmd := m.Update(keyMsg("l"))
	m = next.(model)
	if m.channel != "24.11" || m.altChannel != "unstable" {
		t.Fatalf("channels not swapped: %q / %q", m.channel, m.altChannel)
	}
	if m.state != stateInput {
		t.Fatalf("should return to search, state=%v", m.state)
	}
	if cmd == nil {
		t.Fatal("expected a refresh command after switching channel")
	}
	if n := len(m.rs(CatPackages).items); n != 0 {
		t.Fatalf("stale live results kept after channel switch: %d", n)
	}
	if m.gen[CatPackages] <= gen {
		t.Fatal("live generation not invalidated")
	}
}

func TestChannelOpenFromResults(t *testing.T) {
	m := browseModel("git")
	m.altChannel = "24.11"
	m = press(m, "c")
	if m.state != stateChannel {
		t.Fatalf("c should open channel mode, state=%v", m.state)
	}
	m = press(m, "esc")
	if m.state != stateResults {
		t.Fatalf("esc should return to results, state=%v", m.state)
	}
}
