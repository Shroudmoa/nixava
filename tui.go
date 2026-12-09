package main

import (
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/atotto/clipboard"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

type state int

const (
	stateInput state = iota
	stateCategories
	stateResults
	stateDetail
	stateChannel
	stateHelp
)

// resultState is the per-category list state. Keeping one per category makes
// switching back instant and preserves pin/selection.
type resultState struct {
	items    []Item
	total    int
	elapsed  time.Duration
	cursor   int
	scroll   int
	expanded int
	pinned   map[int]bool
	loading  bool
	loaded   bool
	err      error
}

func newResultState() *resultState {
	return &resultState{expanded: -1, pinned: map[int]bool{}}
}

type indexStatus int

const (
	idxNone indexStatus = iota
	idxBuilding
	idxReady
	idxFailed
)

type searchMsg struct {
	cat     Category
	gen     int
	items   []Item
	total   int
	elapsed time.Duration
	err     error
	append  bool
}

type indexMsg struct {
	cat   Category
	items []Item
	err   error
}

type altMsg struct{ channel string }

type flashMsg struct{}

type shellMsg struct{ err error }

type model struct {
	channel    string
	altChannel string
	size       int
	state      state
	prev       state
	input      textinput.Model

	results    map[Category]*resultState
	gen        map[Category]int
	indexes    map[Category][]Item
	indexState map[Category]indexStatus

	category Category
	width    int
	height   int
	flash    string
}

var (
	colorBorder        = lipgloss.Color("#3a3a3a")
	colorBorderFocused = lipgloss.Color("#d7af87")
	colorTitle         = lipgloss.Color("#d7af87")
	colorMuted         = lipgloss.Color("#707070")
	colorLabel         = lipgloss.Color("#5f8787")
	colorKey           = lipgloss.Color("#d7af87")
	colorText          = lipgloss.Color("#c6c6c6")
	colorGreen         = lipgloss.Color("#87af5f")
	colorError         = lipgloss.Color("#d75f5f")

	titleStyle = lipgloss.NewStyle().Foreground(colorTitle).Bold(true)
	mutedStyle = lipgloss.NewStyle().Foreground(colorMuted)
	labelStyle = lipgloss.NewStyle().Foreground(colorLabel)
	keyStyle   = lipgloss.NewStyle().Foreground(colorKey).Bold(true)
	nameStyle  = lipgloss.NewStyle().Foreground(colorGreen).Bold(true)
	verStyle   = lipgloss.NewStyle().Foreground(colorMuted)
	selStyle   = lipgloss.NewStyle().Foreground(colorTitle).Bold(true)
	errStyle   = lipgloss.NewStyle().Foreground(colorError)
	hlStyle    = lipgloss.NewStyle().Bold(true).Underline(true)
)

func newModel(channel string, query string) model {
	ti := textinput.New()
	ti.Prompt = ""
	ti.Placeholder = "search nix..."
	ti.Focus()
	ti.CharLimit = 256
	ti.Width = 40
	ti.SetValue(query)

	m := model{
		channel:    channel,
		size:       30,
		state:      stateInput,
		input:      ti,
		results:    map[Category]*resultState{},
		gen:        map[Category]int{},
		indexes:    map[Category][]Item{},
		indexState: map[Category]indexStatus{},
		category:   CatPackages,
	}
	if flakes, err := loadFlakes(); err == nil {
		m.indexes[CatFlakes] = flakes
		m.indexState[CatFlakes] = idxReady
	}
	return m
}

func (m model) Init() tea.Cmd {
	cmds := []tea.Cmd{textinput.Blink, m.detectAlt()}
	if m.query() != "" {
		m.searching()
		cmds = append(cmds, m.beginSearch(m.category, false))
	}
	return tea.Batch(cmds...)
}

func (m model) detectAlt() tea.Cmd {
	ch := m.channel
	return func() tea.Msg { return altMsg{channel: detectAltChannel(ch)} }
}

func (m model) query() string { return m.input.Value() }

func (m *model) rs(cat Category) *resultState {
	r := m.results[cat]
	if r == nil {
		r = newResultState()
		m.results[cat] = r
	}
	return r
}

func (m *model) current() *resultState { return m.rs(m.category) }

func (m *model) nextGen(cat Category) int {
	m.gen[cat]++
	return m.gen[cat]
}

// searching marks the active category as loading so the UI reacts instantly.
func (m *model) searching() {
	rs := m.rs(m.category)
	rs.loading = true
	rs.err = nil
}

func (m model) doSearch() tea.Cmd { return m.beginSearch(m.category, false) }

func (m *model) beginSearch(cat Category, appendMore bool) tea.Cmd {
	rs := m.rs(cat)
	q := m.query()
	ch := m.channel
	size := m.size

	// Live providers have nothing to show for an empty query; indexed
	// categories page through their whole index instead.
	if strings.TrimSpace(q) == "" && !cat.indexed() {
		rs.items = nil
		rs.total = 0
		rs.loaded = false
		rs.loading = false
		rs.err = nil
		return nil
	}

	if cat.indexed() && m.indexState[cat] != idxReady {
		if m.indexState[cat] != idxBuilding {
			return m.startIndex(cat)
		}
		return nil
	}

	gen := m.nextGen(cat)
	from := 0
	if appendMore {
		from = len(rs.items)
	}
	rs.loading = true
	if !appendMore {
		rs.err = nil
	}

	target := cat
	switch cat {
	case CatPackages, CatOptions:
		return func() tea.Msg {
			items, total, elapsed, err := searchES(target, q, ch, from, size)
			return searchMsg{cat: target, gen: gen, items: items, total: total, elapsed: elapsed, err: err, append: appendMore}
		}
	case CatWiki:
		return func() tea.Msg {
			items, total, elapsed, err := searchWiki(q, from, size)
			return searchMsg{cat: target, gen: gen, items: items, total: total, elapsed: elapsed, err: err, append: appendMore}
		}
	default:
		all := m.indexes[cat]
		return func() tea.Msg {
			items, total := searchLocal(all, q, from, size)
			return searchMsg{cat: target, gen: gen, items: items, total: total, append: appendMore}
		}
	}
}

func (m *model) startIndex(cat Category) tea.Cmd {
	if m.indexState[cat] == idxBuilding || m.indexState[cat] == idxReady {
		return nil
	}
	m.indexState[cat] = idxBuilding
	m.rs(cat).loading = true
	return func() tea.Msg {
		items, err := loadIndex(cat)
		return indexMsg{cat: cat, items: items, err: err}
	}
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.input.Width = clamp(msg.Width/2-8, 10, 60)
		return m, nil
	case altMsg:
		if m.altChannel == "" {
			m.altChannel = msg.channel
		}
		return m, nil
	case searchMsg:
		return m.onSearch(msg)
	case indexMsg:
		return m.onIndex(msg)
	case flashMsg:
		m.flash = ""
		return m, nil
	case shellMsg:
		return m, nil
	case tea.KeyMsg:
		return m.onKey(msg)
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

func (m model) onSearch(msg searchMsg) (tea.Model, tea.Cmd) {
	if msg.gen != m.gen[msg.cat] {
		return m, nil // stale response
	}
	rs := m.rs(msg.cat)
	rs.loading = false
	if msg.err != nil {
		rs.err = msg.err
		return m, nil
	}
	rs.err = nil
	rs.loaded = true
	rs.total = msg.total
	rs.elapsed = msg.elapsed
	if msg.append {
		rs.items = append(rs.items, msg.items...)
		return m, nil
	}
	rs.items = msg.items
	rs.cursor = 0
	rs.scroll = 0
	rs.pinned = map[int]bool{}
	rs.expanded = -1
	if msg.cat == m.category && len(msg.items) > 0 {
		rs.expanded = 0
		if m.state == stateInput {
			m.state = stateResults
			m.input.Blur()
		}
	}
	return m, nil
}

func (m model) onIndex(msg indexMsg) (tea.Model, tea.Cmd) {
	rs := m.rs(msg.cat)
	rs.loading = false
	if msg.err != nil {
		m.indexState[msg.cat] = idxFailed
		rs.err = msg.err
		return m, nil
	}
	m.indexState[msg.cat] = idxReady
	m.indexes[msg.cat] = msg.items
	if msg.cat == m.category {
		return m, m.beginSearch(msg.cat, false)
	}
	return m, nil
}

func (m model) onKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	if k == "ctrl+c" {
		return m, tea.Quit
	}

	if m.state == stateHelp {
		if k == "?" || k == "esc" || k == "q" {
			m.state = m.prev
			if m.state == stateInput {
				m.input.Focus()
				return m, textinput.Blink
			}
		}
		return m, nil
	}
	if k == "?" && m.state != stateInput {
		m.prev = m.state
		m.state = stateHelp
		m.input.Blur()
		return m, nil
	}
	if m.state == stateChannel {
		return m.onKeyChannel(msg)
	}
	if m.state == stateInput {
		return m.onKeyInput(msg)
	}

	// Browse states share category switching and shortcuts.
	switch k {
	case "q":
		return m, tea.Quit
	case "/":
		m.state = stateInput
		m.input.Focus()
		return m, textinput.Blink
	case "c":
		if m.altChannel != "" {
			m.prev = m.state
			m.state = stateChannel
			m.input.Blur()
		} else {
			return m, m.setFlash("no other channel detected")
		}
		return m, nil
	case "tab":
		return m, m.cycleCategory(1)
	case "shift+tab":
		return m, m.cycleCategory(-1)
	case "1", "2", "3", "4", "5", "6":
		return m, m.activateCategory(Category(k[0]-'1'), true)
	}

	switch m.state {
	case stateCategories:
		return m.onKeyCategories(msg)
	case stateResults:
		return m.onKeyResults(msg)
	case stateDetail:
		return m.onKeyDetail(msg)
	}
	return m, nil
}

func (m model) onKeyInput(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		if m.query() != "" {
			m.input.SetValue("")
			m.clearCurrent()
			m.input.Focus()
			return m, textinput.Blink
		}
		return m, tea.Quit
	case "enter":
		if m.query() != "" || m.category.indexed() {
			m.searching()
			return m, m.doSearch()
		}
		return m, nil
	case "down":
		if rs := m.current(); len(rs.items) > 0 {
			m.state = stateResults
			m.input.Blur()
			rs.expanded = rs.cursor
			m.ensureVisible()
			return m, nil
		}
		return m, nil
	case "up":
		if m.altChannel != "" {
			m.state = stateChannel
			m.input.Blur()
		}
		return m, nil
	case "tab":
		return m, m.cycleCategory(1)
	case "shift+tab":
		return m, m.cycleCategory(-1)
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

func (m model) onKeyCategories(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "j", "down":
		return m, m.moveCategory(1)
	case "k", "up":
		return m, m.moveCategory(-1)
	case "l", "right", "enter":
		m.state = stateResults
		rs := m.current()
		if len(rs.items) > 0 {
			rs.expanded = rs.cursor
			m.ensureVisible()
		}
		return m, nil
	case "h", "left":
		m.state = stateInput
		m.input.Focus()
		return m, textinput.Blink
	}
	return m, nil
}

func (m model) onKeyResults(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	rs := m.current()
	switch msg.String() {
	case "j", "down":
		return m, m.moveCursor(1)
	case "k", "up":
		return m, m.moveCursor(-1)
	case "g", "home":
		rs.cursor = 0
		rs.scroll = 0
		rs.expanded = 0
		m.ensureVisible()
		return m, nil
	case "G", "end":
		if len(rs.items) > 0 {
			rs.cursor = len(rs.items) - 1
			rs.expanded = rs.cursor
			m.ensureVisible()
			return m, m.maybePage()
		}
		return m, nil
	case "ctrl+d", "pgdown":
		return m, m.moveCursor(m.listRows())
	case "ctrl+u", "pgup":
		return m, m.moveCursor(-m.listRows())
	case "l", "right":
		if len(rs.items) > 0 {
			m.state = stateDetail
			rs.expanded = rs.cursor
		}
		return m, nil
	case "h", "left":
		m.state = stateCategories
		return m, nil
	case "enter":
		if len(rs.items) == 0 {
			return m, nil
		}
		if rs.expanded == rs.cursor {
			rs.expanded = -1
		} else {
			rs.expanded = rs.cursor
		}
		m.ensureVisible()
		return m, nil
	case " ":
		if len(rs.items) > 0 {
			m.togglePin()
		}
		return m, nil
	}
	return m, m.itemAction(msg.String())
}

func (m model) onKeyDetail(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	rs := m.current()
	switch msg.String() {
	case "j", "down":
		return m, m.moveCursor(1)
	case "k", "up":
		return m, m.moveCursor(-1)
	case "h", "left":
		m.state = stateResults
		return m, nil
	case "l", "right":
		m.state = stateResults
		return m, nil
	case "g", "home":
		rs.cursor = 0
		rs.scroll = 0
		rs.expanded = 0
		m.ensureVisible()
		return m, nil
	case "G", "end":
		if len(rs.items) > 0 {
			rs.cursor = len(rs.items) - 1
			rs.expanded = rs.cursor
			m.ensureVisible()
			return m, m.maybePage()
		}
		return m, nil
	case "enter":
		if len(rs.items) > 0 {
			if rs.expanded == rs.cursor {
				rs.expanded = -1
			} else {
				rs.expanded = rs.cursor
			}
		}
		return m, nil
	case " ":
		if len(rs.items) > 0 {
			m.togglePin()
		}
		return m, nil
	}
	return m, m.itemAction(msg.String())
}

func (m model) onKeyChannel(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	back := func() (tea.Model, tea.Cmd) {
		m.state = m.prev
		if m.state == stateInput {
			m.input.Focus()
			return m, textinput.Blink
		}
		m.input.Blur()
		return m, nil
	}
	switch msg.String() {
	case "esc", "enter", "c", "q", "j", "down":
		return back()
	case "left", "h", "right", "l":
		if m.altChannel != "" {
			m.channel, m.altChannel = m.altChannel, m.channel
			m.invalidateLive()
			m.state = m.prev
			if m.state == stateInput {
				m.input.Focus()
			}
			if m.query() != "" {
				return m, m.refreshActive()
			}
			return m, nil
		}
		return back()
	}
	return m, nil
}

// itemAction runs the shared per-item commands (copy, open, snippets).
func (m *model) itemAction(k string) tea.Cmd {
	it := m.currentItem()
	if it == nil {
		return nil
	}
	switch k {
	case "y":
		return m.copyValue(it.Title, "copied: "+it.Title)
	case "e":
		if c, ok := it.command("nix-env"); ok {
			return m.copyValue(c, "copied: "+c)
		}
	case "p":
		if c, ok := it.command("nix profile"); ok {
			return m.copyValue(c, "copied: "+c)
		}
	case "s":
		if c, ok := it.command("snippet"); ok {
			return m.copyValue(c, "copied: "+c)
		}
		return m.setFlash("no snippet for this item")
	case "o":
		u := it.Source
		if u == "" {
			u = it.Homepage
		}
		if u == "" {
			return m.setFlash("nothing to open")
		}
		exec.Command("xdg-open", u).Start()
		return m.setFlash("opened: " + u)
	case "r":
		if m.category != CatPackages {
			return m.setFlash("nix-shell is only for packages")
		}
		c := exec.Command("nix-shell", "-p", it.Title)
		return tea.ExecProcess(c, func(err error) tea.Msg { return shellMsg{err: err} })
	}
	return nil
}

func (m *model) togglePin() {
	rs := m.current()
	if rs.pinned[rs.cursor] {
		delete(rs.pinned, rs.cursor)
	} else {
		rs.pinned[rs.cursor] = true
	}
}

func (m *model) copyValue(v, label string) tea.Cmd {
	if v == "" {
		return nil
	}
	clipboard.WriteAll(v)
	return m.setFlash(label)
}

func (m *model) clearCurrent() {
	rs := m.current()
	rs.items = nil
	rs.total = 0
	rs.loaded = false
	rs.loading = false
	rs.err = nil
	rs.cursor = 0
	rs.scroll = 0
	rs.expanded = -1
	rs.pinned = map[int]bool{}
	m.gen[m.category]++
}

// invalidateLive drops live results after a channel switch.
func (m *model) invalidateLive() {
	for _, c := range []Category{CatPackages, CatOptions} {
		m.results[c] = newResultState()
		m.gen[c]++
	}
}

func (m *model) refreshActive() tea.Cmd {
	if m.category.indexed() && m.indexState[m.category] != idxReady {
		return nil
	}
	return m.beginSearch(m.category, false)
}

func (m *model) cycleCategory(dir int) tea.Cmd {
	next := Category((int(m.category) + dir + int(categoryCount)) % int(categoryCount))
	return m.activateCategory(next, true)
}

func (m *model) moveCategory(dir int) tea.Cmd {
	next := Category((int(m.category) + dir + int(categoryCount)) % int(categoryCount))
	return m.activateCategory(next, false)
}

// activateCategory switches category, starts an index build if needed, and
// re-runs the current query (or browses an indexed category).
func (m *model) activateCategory(cat Category, toResults bool) tea.Cmd {
	if !cat.valid() {
		return nil
	}
	m.category = cat
	if toResults {
		m.state = stateResults
		m.input.Blur()
		rs := m.rs(cat)
		if len(rs.items) > 0 {
			rs.expanded = rs.cursor
		}
	}
	if cat.indexed() {
		switch m.indexState[cat] {
		case idxReady:
			return m.beginSearch(cat, false)
		case idxNone, idxFailed:
			return m.startIndex(cat)
		default:
			return nil
		}
	}
	return m.beginSearch(cat, false)
}

func (m *model) moveCursor(d int) tea.Cmd {
	rs := m.current()
	if len(rs.items) == 0 {
		return nil
	}
	rs.cursor = clamp(rs.cursor+d, 0, len(rs.items)-1)
	if rs.expanded >= 0 {
		rs.expanded = rs.cursor
	}
	m.ensureVisible()
	return m.maybePage()
}

func (m *model) maybePage() tea.Cmd {
	rs := m.current()
	if rs.loading || !rs.loaded {
		return nil
	}
	if len(rs.items) < rs.total && rs.cursor >= len(rs.items)-3 {
		return m.beginSearch(m.category, true)
	}
	return nil
}

func (m *model) ensureVisible() {
	rs := m.current()
	rows := m.listRows()
	if rows < 1 {
		rows = 1
	}
	if rs.cursor < rs.scroll {
		rs.scroll = rs.cursor
	}
	if rs.cursor >= rs.scroll+rows {
		rs.scroll = rs.cursor - rows + 1
	}
	if rs.scroll < 0 {
		rs.scroll = 0
	}
}

func (m *model) currentItem() *Item {
	rs := m.current()
	if len(rs.items) == 0 || rs.cursor < 0 || rs.cursor >= len(rs.items) {
		return nil
	}
	return &rs.items[rs.cursor]
}

func (m *model) setFlash(msg string) tea.Cmd {
	m.flash = msg
	return tea.Tick(2*time.Second, func(time.Time) tea.Msg { return flashMsg{} })
}

// --- layout ---------------------------------------------------------------

func (m model) mainHeight() int {
	h := m.height - 3
	if h < 6 {
		h = 6
	}
	return h
}

// listRows is the number of visible result rows inside a panel.
func (m model) listRows() int {
	rows := m.mainHeight() - 2
	if rows < 1 {
		rows = 1
	}
	return rows
}

// layout returns rail, list and detail widths plus the panel height.
func (m model) layout() (railW, listW, detailW, mainH int) {
	mainH = m.mainHeight()
	w := m.width
	switch {
	case w <= 0:
		return 0, 80, 0, mainH
	case w < 46:
		return 0, w, 0, mainH
	case w < 80:
		railW = clamp(w/5, 14, 18)
		return railW, w - railW, 0, mainH
	default:
		railW = clamp(w/6, 18, 22)
		detailW = clamp(w*36/100, 26, 56)
		listW = w - railW - detailW
		if listW < 26 {
			detailW = w - railW - 26
			if detailW < 0 {
				detailW = 0
			}
			listW = w - railW - detailW
		}
		if listW < 20 {
			railW = 0
			detailW = 0
			listW = w
		}
		return railW, listW, detailW, mainH
	}
}

// --- panels ---------------------------------------------------------------

func panelTop(width int, title string, counter string, focused bool) string {
	if width < 4 {
		width = 4
	}
	border := mutedStyle
	tStyle := mutedStyle
	if focused {
		border = lipgloss.NewStyle().Foreground(colorBorderFocused)
		tStyle = titleStyle
	}
	inner := width - 2
	titleText := "┤" + title + "├"
	titleW := lipgloss.Width(titleText)
	if titleW > inner {
		title = trunc(title, max(0, inner-3))
		titleText = "┤" + title + "├"
		titleW = lipgloss.Width(titleText)
	}
	counterText := ""
	counterW := 0
	if counter != "" {
		counterText = "┤" + counter + "├"
		counterW = lipgloss.Width(counterText)
	}
	fill := inner - titleW - counterW
	if fill < 0 {
		counterText = ""
		counterW = 0
		fill = inner - titleW
		if fill < 0 {
			fill = 0
		}
	}
	return border.Render("╭") + tStyle.Render(titleText) + border.Render(strings.Repeat("─", fill)) + mutedStyle.Render(counterText) + border.Render("╮")
}

func panelBottom(width int, hint string, focused bool) string {
	if width < 4 {
		width = 4
	}
	border := mutedStyle
	if focused {
		border = lipgloss.NewStyle().Foreground(colorBorderFocused)
	}
	inner := width - 2
	if hint == "" || !focused {
		return border.Render("╰" + strings.Repeat("─", inner) + "╯")
	}
	h := " " + hint + " "
	hw := lipgloss.Width(h)
	if hw > inner {
		h = trunc(h, inner)
		hw = lipgloss.Width(h)
	}
	left := (inner - hw) / 2
	right := inner - hw - left
	return border.Render("╰"+strings.Repeat("─", left)) + mutedStyle.Render(h) + border.Render(strings.Repeat("─", right)+"╯")
}

func panelLine(width int, content string, focused bool) string {
	if width < 4 {
		width = 4
	}
	border := mutedStyle
	if focused {
		border = lipgloss.NewStyle().Foreground(colorBorderFocused)
	}
	inner := width - 2
	w := lipgloss.Width(content)
	pad := inner - w
	if pad < 0 {
		content = truncANSI(content, inner)
		pad = inner - lipgloss.Width(content)
		if pad < 0 {
			pad = 0
		}
	}
	return border.Render("│") + content + strings.Repeat(" ", pad) + border.Render("│")
}

func truncANSI(s string, maxW int) string {
	if maxW <= 0 {
		return ""
	}
	if ansi.StringWidth(s) <= maxW {
		return s
	}
	return ansi.Truncate(s, maxW, "…")
}

// --- view -----------------------------------------------------------------

func (m model) View() string {
	if m.width == 0 {
		return "loading..."
	}
	if m.state == stateHelp {
		return m.viewHelp()
	}

	var b strings.Builder
	b.WriteString(m.topBar())
	b.WriteString("\n")
	b.WriteString(m.inputLine())
	b.WriteString("\n")

	railW, listW, detailW, mainH := m.layout()
	rail := m.renderRail(railW, mainH, m.state == stateCategories)
	list := m.renderList(listW, mainH, m.state == stateResults)
	detail := m.renderDetail(detailW, mainH, m.state == stateDetail)

	for i := 0; i < mainH; i++ {
		switch {
		case detailW > 0:
			b.WriteString(rail[i] + list[i] + detail[i])
		case railW > 0:
			b.WriteString(rail[i] + list[i])
		default:
			b.WriteString(list[i])
		}
		b.WriteString("\n")
	}
	b.WriteString(m.statusLine())
	return b.String()
}

func (m model) topBar() string {
	left := titleStyle.Render("nixava")
	var right string
	if m.state == stateChannel {
		right = mutedStyle.Render("channel: ") + selStyle.Render(m.channel)
		if m.altChannel != "" {
			right += mutedStyle.Render("  " + m.altChannel)
		}
		right += mutedStyle.Render("  h/l switch")
	} else {
		right = mutedStyle.Render("channel: " + m.channel)
		if m.altChannel != "" {
			right += mutedStyle.Render("  (" + m.altChannel + ")")
		}
	}
	lw := lipgloss.Width(left)
	avail := m.width - lw - 3
	if avail < 1 {
		// Extremely narrow: drop the wordmark before the channel label.
		left, lw = "", 0
		avail = m.width - 2
	}
	if avail < 1 {
		avail = 1
	}
	if lipgloss.Width(right) > avail {
		right = truncANSI(right, avail)
	}
	gap := m.width - lw - lipgloss.Width(right) - 2
	if gap < 1 {
		gap = 1
	}
	return " " + left + strings.Repeat(" ", gap) + right + " "
}

func (m model) inputLine() string {
	prompt := mutedStyle.Render(" > ")
	if m.state == stateInput {
		prompt = lipgloss.NewStyle().Foreground(colorBorderFocused).Render(" > ")
	}
	// Keep the text field inside the terminal even before the first resize.
	if maxW := m.width - 4; m.input.Width > maxW {
		if maxW < 1 {
			maxW = 1
		}
		m.input.Width = maxW
	}
	line := prompt + m.input.View()
	if pad := m.width - lipgloss.Width(line) - 1; pad > 0 {
		line += strings.Repeat(" ", pad)
	}
	return line + " "
}

func (m model) statusLine() string {
	left := ""
	rs := m.current()
	switch {
	case m.flash != "":
		left = " " + lipgloss.NewStyle().Foreground(colorGreen).Bold(true).Render(m.flash)
	case rs.err != nil:
		left = " " + errStyle.Render(fmt.Sprintf("%v", rs.err))
	case m.category.indexed() && m.indexState[m.category] == idxBuilding:
		left = mutedStyle.Render(" building " + categories[m.category].hint + " index...")
	case rs.loading:
		left = mutedStyle.Render(" searching...")
	case len(rs.items) > 0:
		left = mutedStyle.Render(fmt.Sprintf(" %d/%d  %dms", len(rs.items), rs.total, rs.elapsed.Milliseconds()))
	}
	right := mutedStyle.Render(m.hints() + " ")
	rw := lipgloss.Width(right)
	if rw > m.width {
		right = truncANSI(right, m.width)
		rw = lipgloss.Width(right)
		left = ""
	}
	if maxLeft := m.width - rw - 1; maxLeft >= 0 && lipgloss.Width(left) > maxLeft {
		left = truncANSI(left, maxLeft)
	}
	gap := m.width - lipgloss.Width(left) - rw
	if gap < 0 {
		gap = 0
	}
	return left + strings.Repeat(" ", gap) + right
}

func (m model) hints() string {
	switch m.state {
	case stateInput:
		return "enter:search  tab:category  up:channel  ?:help  esc:clear"
	case stateCategories:
		return "j/k:category  1-6:jump  l:results  h:search  ?:help"
	case stateResults:
		return "j/k:move  enter:expand  l:detail  h:rail  space:pin  c:channel  y/e/p:copy  o:open"
	case stateDetail:
		return "j/k:move  h:results  1-6:category  c:channel  s:snippet  o:open  ?:help"
	case stateChannel:
		return "h/l:switch  enter:apply  esc:back"
	}
	return ""
}

func (m model) renderRail(width, height int, focused bool) []string {
	if width <= 0 || height <= 0 {
		return nil
	}
	lines := make([]string, 0, height)
	lines = append(lines, panelTop(width, "categories", "", focused))

	innerH := height - 2
	contentW := width - 4
	for c := Category(0); c < categoryCount; c++ {
		if len(lines)-1 >= innerH {
			break
		}
		selected := c == m.category
		mark, style := "  ", mutedStyle
		if selected {
			mark, style = "▸ ", selStyle
		}
		label := fmt.Sprintf("%s%d %s", mark, int(c)+1, categories[c].short)
		status := m.catStatus(c)
		line := style.Render(trunc(label, max(1, contentW)))
		if status != "" {
			pad := contentW - lipgloss.Width(line) - lipgloss.Width(status)
			if pad > 0 {
				line += strings.Repeat(" ", pad) + mutedStyle.Render(status)
			}
		}
		lines = append(lines, panelLine(width, " "+line, focused))
	}
	for len(lines) < height-1 {
		lines = append(lines, panelLine(width, "", focused))
	}
	lines = append(lines, panelBottom(width, "j/k  l results", focused))
	return lines
}

func (m model) catStatus(c Category) string {
	if c.indexed() {
		switch m.indexState[c] {
		case idxBuilding:
			return "…"
		case idxFailed:
			return "!"
		case idxReady:
			if n := len(m.indexes[c]); n > 0 {
				return fmt.Sprint(n)
			}
		}
		return ""
	}
	if rs := m.results[c]; rs != nil && rs.loaded {
		return fmt.Sprint(rs.total)
	}
	return ""
}

func (m model) renderList(width, height int, focused bool) []string {
	if width <= 0 || height <= 0 {
		return nil
	}
	rs := m.current()
	counter := ""
	if rs != nil && len(rs.items) > 0 {
		counter = fmt.Sprintf("%d/%d", rs.cursor+1, rs.total)
	} else if rs != nil && rs.total > 0 {
		counter = fmt.Sprintf("0/%d", rs.total)
	}

	lines := make([]string, 0, height)
	lines = append(lines, panelTop(width, categories[m.category].name, counter, focused))

	empty := func(msg string) []string {
		lines = append(lines, panelLine(width, " "+mutedStyle.Render(msg), focused))
		for len(lines) < height-1 {
			lines = append(lines, panelLine(width, "", focused))
		}
		lines = append(lines, panelBottom(width, "", focused))
		return lines
	}

	switch {
	case rs.err != nil:
		return empty("error: " + rs.err.Error())
	case m.category.indexed() && m.indexState[m.category] == idxBuilding:
		return empty("building index from " + categories[m.category].hint + "...")
	case rs.loading && len(rs.items) == 0:
		return empty("searching...")
	case len(rs.items) == 0:
		if m.query() != "" {
			return empty("no results")
		}
		return empty(m.emptyHint())
	}

	innerH := height - 2
	if innerH < 1 {
		innerH = 1
	}
	contentW := width - 4
	if contentW < 10 {
		contentW = 10
	}

	for i := 0; i < innerH; i++ {
		idx := rs.scroll + i
		if idx >= len(rs.items) {
			lines = append(lines, panelLine(width, "", focused))
			continue
		}
		it := rs.items[idx]
		selected := idx == rs.cursor

		mark := "  "
		if selected {
			mark = lipgloss.NewStyle().Foreground(colorBorderFocused).Bold(true).Render("> ")
		}
		pin := " "
		if rs.pinned[idx] {
			pin = labelStyle.Render("*")
		}
		meta := itemMeta(it)
		nameMax := contentW - lipgloss.Width(meta) - 5
		if nameMax < 8 {
			nameMax = 8
		}
		name := trunc(it.Title, nameMax)
		if selected {
			name = selStyle.Render(name)
		} else {
			name = hl(name, m.query())
		}
		space := contentW - 2 - 1 - lipgloss.Width(name) - lipgloss.Width(meta)
		if space < 1 {
			space = 1
		}
		line := mark + pin + name + strings.Repeat(" ", space) + verStyle.Render(meta)
		lines = append(lines, panelLine(width, " "+line, focused))
	}

	hint := "j/k move  enter expand  space pin"
	lines = append(lines, panelBottom(width, hint, focused))
	return lines
}

func (m model) emptyHint() string {
	switch m.category {
	case CatHomeManager, CatDarwin, CatFlakes:
		return "type to filter, or browse"
	case CatOptions:
		return "search NixOS options"
	case CatWiki:
		return "search the NixOS wiki"
	}
	return "type and press enter"
}

func (m model) renderDetail(width, height int, focused bool) []string {
	if width <= 0 || height <= 0 {
		return nil
	}
	lines := make([]string, 0, height)
	lines = append(lines, panelTop(width, "detail", "", focused))

	it := m.currentItem()
	if it == nil {
		lines = append(lines, panelLine(width, " "+mutedStyle.Render("no selection"), focused))
		for len(lines) < height-1 {
			lines = append(lines, panelLine(width, "", focused))
		}
		lines = append(lines, panelBottom(width, "", focused))
		return lines
	}

	rs := m.current()
	innerH := height - 2
	if innerH < 1 {
		innerH = 1
	}
	contentW := width - 4
	if contentW < 10 {
		contentW = 10
	}
	query := m.query()

	full := width > 0
	if rs.expanded != rs.cursor {
		full = false
	}

	add := func(s string) {
		if len(lines)-1 < innerH {
			lines = append(lines, panelLine(width, " "+s, focused))
		}
	}
	addWrap := func(prefix, value string, style lipgloss.Style, styled bool) {
		if value == "" {
			return
		}
		avail := contentW - lipgloss.Width(prefix)
		if avail < 10 {
			avail = 10
		}
		for i, w := range wrapText(value, avail) {
			if len(lines)-1 >= innerH {
				return
			}
			v := w
			if styled {
				v = style.Render(w)
			}
			if i == 0 {
				lines = append(lines, panelLine(width, " "+prefix+v, focused))
			} else {
				lines = append(lines, panelLine(width, " "+strings.Repeat(" ", lipgloss.Width(prefix))+v, focused))
			}
		}
	}

	name := hl(it.Title, query)
	head := name
	if it.Version != "" {
		head += "  " + verStyle.Render(it.Version)
	}
	if it.Type != "" {
		head += "  " + mutedStyle.Render("("+trunc(it.Type, 40)+")")
	}
	if exactMatchItem(*it, query) {
		head += "  " + lipgloss.NewStyle().Foreground(colorGreen).Bold(true).Render("*")
	}
	add(head)

	if it.Desc != "" && it.Desc != "-" {
		addWrap("", hl(it.Desc, query), lipgloss.NewStyle(), false)
	}
	if !full {
		add("")
		add(mutedStyle.Render("enter to expand"))
		for len(lines) < height-1 {
			lines = append(lines, panelLine(width, "", focused))
		}
		lines = append(lines, panelBottom(width, "", focused))
		return lines
	}

	add("")
	seen := map[string]bool{}
	addProp := func(label, val string) {
		if strings.TrimSpace(val) == "" || seen[val] {
			return
		}
		seen[val] = true
		addWrap(labelStyle.Render(fmt.Sprintf("%-9s", label)), val, lipgloss.NewStyle(), false)
	}
	addProp("type", it.Type)
	addProp("default", it.Default)
	addProp("example", it.Example)
	if len(it.Programs) > 0 {
		addProp("programs", strings.Join(it.Programs, "  "))
	}
	addProp("license", it.License)
	for _, kv := range it.Extra {
		addProp(kv.Label, kv.Value)
	}
	addProp("home", it.Homepage)
	if it.Source != "" && it.Source != it.Homepage {
		addProp("source", it.Source)
	}

	var cmds []Command
	for _, c := range it.Commands {
		if c.Value == it.Homepage || c.Value == it.Source {
			continue
		}
		cmds = append(cmds, c)
	}
	if len(cmds) > 0 {
		add("")
		for _, c := range cmds {
			addWrap(labelStyle.Render(fmt.Sprintf("%-9s", c.Label)), c.Value, mutedStyle, true)
		}
	}

	for len(lines) < height-1 {
		lines = append(lines, panelLine(width, "", focused))
	}
	lines = append(lines, panelBottom(width, "", focused))
	return lines
}

func (m model) viewHelp() string {
	var b strings.Builder
	b.WriteString("\n")
	b.WriteString("  " + titleStyle.Render("keys") + "\n\n")
	rows := []struct{ k, d string }{
		{"1-6", "jump to a category"},
		{"tab/shift+tab", "cycle categories"},
		{"j/k", "move (rail or results)"},
		{"h/l", "rail / results / detail"},
		{"/", "focus search"},
		{"enter", "search / expand"},
		{"space", "pin result"},
		{"y", "copy name"},
		{"e / p", "copy nix-env / nix profile"},
		{"s", "copy snippet (options)"},
		{"r", "nix-shell -p (packages)"},
		{"o", "open source / homepage"},
		{"c", "switch channel"},
		{"g / G", "top / bottom"},
		{"ctrl+d / ctrl+u", "page down / up"},
		{"esc", "back / clear / quit"},
		{"q", "quit"},
		{"?", "toggle help"},
	}
	for _, r := range rows {
		b.WriteString(fmt.Sprintf("  %s %s\n", keyStyle.Render(fmt.Sprintf("%-15s", r.k)), r.d))
	}
	b.WriteString("\n")
	b.WriteString("  " + titleStyle.Render("categories") + "\n")
	for c := Category(0); c < categoryCount; c++ {
		b.WriteString(fmt.Sprintf("  %s %s %s\n",
			keyStyle.Render(fmt.Sprintf("%d", int(c)+1)),
			fmt.Sprintf("%-11s", categories[c].name),
			mutedStyle.Render(categories[c].hint),
		))
	}
	b.WriteString("\n")
	b.WriteString(mutedStyle.Render("  ? or esc to close"))
	b.WriteString("\n")

	lines := strings.Split(strings.TrimRight(b.String(), "\n"), "\n")
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		if m.width > 0 {
			l = fit(l, m.width)
		}
		out = append(out, l)
	}
	if m.height > 0 && len(out) > m.height {
		out = out[:m.height]
	}
	for len(out) < m.height {
		out = append(out, fit("", m.width))
	}
	return strings.Join(out, "\n")
}

// --- helpers --------------------------------------------------------------

func itemMeta(it Item) string {
	switch {
	case it.Version != "":
		return it.Version
	case it.Type != "":
		return trunc(it.Type, 18)
	}
	for _, kv := range it.Extra {
		if kv.Label == "kind" {
			return kv.Value
		}
	}
	return ""
}

func (it Item) command(label string) (string, bool) {
	for _, c := range it.Commands {
		if strings.EqualFold(c.Label, label) {
			return c.Value, true
		}
	}
	return "", false
}

var queryReCache struct {
	q  string
	re *regexp.Regexp
}

func queryRe(query string) *regexp.Regexp {
	if query == "" {
		return nil
	}
	if queryReCache.q == query {
		return queryReCache.re
	}
	terms := strings.Fields(query)
	parts := make([]string, 0, len(terms))
	for _, t := range terms {
		parts = append(parts, regexp.QuoteMeta(t))
	}
	re, err := regexp.Compile("(?i)" + strings.Join(parts, "|"))
	if err != nil {
		return nil
	}
	queryReCache.q = query
	queryReCache.re = re
	return re
}

func hl(s, query string) string {
	re := queryRe(query)
	if re == nil {
		return s
	}
	return re.ReplaceAllStringFunc(s, func(m string) string { return hlStyle.Render(m) })
}

func exactMatchItem(it Item, query string) bool {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return false
	}
	if strings.ToLower(it.Title) == q {
		return true
	}
	for _, p := range it.Programs {
		if strings.ToLower(p) == q {
			return true
		}
	}
	return false
}

func trunc(s string, max int) string {
	if max <= 0 || ansi.StringWidth(s) <= max {
		return s
	}
	return ansi.Truncate(s, max, "…")
}

func run(channel, query string) error {
	p := tea.NewProgram(newModel(channel, query), tea.WithAltScreen())
	_, err := p.Run()
	return err
}
