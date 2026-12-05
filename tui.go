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
)

type state int

const (
	stateInput state = iota
	stateChannel
	stateResults
	stateDetail
	stateHelp
)

type searchMsg struct {
	results []Hit
	total   int
	elapsed time.Duration
	err     error
}

type pageMsg struct {
	results []Hit
	err     error
}

type altMsg struct {
	channel string
}

type flashMsg struct{}

type shellMsg struct{ err error }

type model struct {
	channel     string
	altChannel  string
	size        int
	state       state
	prev        state
	input       textinput.Model
	results     []Hit
	total       int
	elapsed     time.Duration
	cursor      int
	expanded    int
	pinned      map[int]bool
	expandAll   bool
	scroll      int
	searching   bool
	loadingMore bool
	err         error
	flash       string
	width       int
	height      int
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
	ti.Placeholder = "search packages..."
	ti.Focus()
	ti.CharLimit = 256
	ti.Width = 40
	ti.SetValue(query)
	return model{
		channel:  channel,
		size:     30,
		state:    stateInput,
		expanded: -1,
		pinned:   map[int]bool{},
		input:    ti,
	}
}

func (m model) Init() tea.Cmd {
	cmds := []tea.Cmd{textinput.Blink, m.detectAlt()}
	if m.input.Value() != "" {
		cmds = append(cmds, m.doSearch())
	}
	return tea.Batch(cmds...)
}

func (m model) detectAlt() tea.Cmd {
	ch := m.channel
	return func() tea.Msg {
		return altMsg{channel: detectAltChannel(ch)}
	}
}

func (m model) doSearch() tea.Cmd {
	q := m.input.Value()
	ch := m.channel
	size := m.size
	return func() tea.Msg {
		res, elapsed, err := search(q, ch, size, 0)
		if err != nil {
			return searchMsg{err: err}
		}
		return searchMsg{results: res.Hits.Hits, total: res.Hits.Total.Value, elapsed: elapsed}
	}
}

func (m model) loadMore() tea.Cmd {
	q := m.input.Value()
	ch := m.channel
	size := m.size
	from := len(m.results)
	return func() tea.Msg {
		res, _, err := search(q, ch, size, from)
		if err != nil {
			return pageMsg{err: err}
		}
		return pageMsg{results: res.Hits.Hits}
	}
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.input.Width = max(10, min(msg.Width/2-8, 60))
		return m, nil
	case altMsg:
		if m.altChannel == "" {
			m.altChannel = msg.channel
		}
		return m, nil
	case searchMsg:
		m.searching = false
		m.loadingMore = false
		if msg.err != nil {
			m.err = msg.err
			return m, nil
		}
		m.err = nil
		m.results = msg.results
		m.total = msg.total
		m.elapsed = msg.elapsed
		m.cursor = 0
		m.scroll = 0
		m.pinned = map[int]bool{}
		if len(m.results) > 0 {
			m.state = stateResults
			m.expanded = 0
			m.input.Blur()
		} else {
			m.expanded = -1
		}
		return m, nil
	case pageMsg:
		m.loadingMore = false
		if msg.err == nil && len(msg.results) > 0 {
			m.results = append(m.results, msg.results...)
		}
		return m, nil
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

func (m model) onKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c":
		return m, tea.Quit
	case "?":
		if m.state == stateHelp {
			m.state = m.prev
			return m, nil
		}
		if m.state == stateResults || m.state == stateChannel || m.state == stateDetail {
			m.prev = m.state
			m.state = stateHelp
			return m, nil
		}
	case "esc":
		if m.state == stateHelp {
			m.state = m.prev
			return m, nil
		}
		if m.state == stateChannel {
			m.state = stateInput
			m.input.Focus()
			return m, textinput.Blink
		}
		if m.state == stateResults {
			m.state = stateInput
			m.input.Focus()
			return m, textinput.Blink
		}
		if m.state == stateDetail {
			m.state = stateResults
			return m, nil
		}
		if m.input.Value() == "" {
			return m, tea.Quit
		}
		m.input.SetValue("")
		m.input.Focus()
		m.results = nil
		m.total = 0
		m.expanded = -1
		m.pinned = map[int]bool{}
		m.err = nil
		return m, nil
	case "q":
		if m.state == stateResults || m.state == stateDetail {
			return m, tea.Quit
		}
	case "enter":
		if m.state == stateChannel {
			m.state = stateInput
			m.input.Focus()
			return m, textinput.Blink
		}
		if (m.state == stateResults || m.state == stateDetail) && len(m.results) > 0 {
			if m.expanded == m.cursor {
				m.expanded = -1
			} else {
				m.expanded = m.cursor
			}
			m.ensureVisible()
			return m, nil
		}
		if m.input.Value() != "" {
			m.searching = true
			m.err = nil
			return m, m.doSearch()
		}
		return m, nil
	case "up", "k":
		if msg.String() == "k" && (m.state == stateInput || m.state == stateChannel) {
			if m.state == stateInput {
				break
			}
			return m, nil
		}
		if m.state == stateChannel {
			return m, nil
		}
		if m.state == stateInput {
			if msg.String() == "up" && m.altChannel != "" {
				m.state = stateChannel
				m.input.Blur()
			}
			return m, nil
		}
		if m.state == stateResults && len(m.results) > 0 {
			if m.cursor > 0 {
				m.cursor--
				m.expanded = m.cursor
				m.ensureVisible()
			}
			return m, nil
		}
		if m.state == stateDetail {
			return m, nil
		}
		return m, nil
	case "down", "j":
		if msg.String() == "j" && (m.state == stateInput || m.state == stateChannel) {
			if m.state == stateInput {
				break
			}
			m.state = stateInput
			m.input.Focus()
			return m, textinput.Blink
		}
		if m.state == stateChannel {
			m.state = stateInput
			m.input.Focus()
			return m, textinput.Blink
		}
		if m.state == stateInput {
			if msg.String() == "down" && len(m.results) > 0 {
				m.state = stateResults
				m.input.Blur()
				m.cursor = 0
				m.expanded = 0
				m.ensureVisible()
				return m, nil
			}
			return m, nil
		}
		if m.state == stateResults && len(m.results) > 0 {
			if m.cursor < len(m.results)-1 {
				m.cursor++
			}
			m.expanded = m.cursor
			m.ensureVisible()
			if m.cursor >= len(m.results)-3 && len(m.results) < m.total && !m.loadingMore {
				m.loadingMore = true
				return m, m.loadMore()
			}
			return m, nil
		}
		if m.state == stateDetail {
			return m, nil
		}
		return m, nil
	case "left", "h":
		if m.state == stateChannel && m.altChannel != "" && !m.searching {
			m.channel, m.altChannel = m.altChannel, m.channel
			m.results = nil
			m.total = 0
			m.cursor = 0
			m.scroll = 0
			m.expanded = -1
			m.pinned = map[int]bool{}
			if m.input.Value() != "" {
				m.searching = true
				return m, m.doSearch()
			}
			return m, nil
		}
		if m.state == stateChannel {
			return m, nil
		}
	case "right", "l":
		if m.state == stateChannel && m.altChannel != "" && !m.searching {
			m.channel, m.altChannel = m.altChannel, m.channel
			m.results = nil
			m.total = 0
			m.cursor = 0
			m.scroll = 0
			m.expanded = -1
			m.pinned = map[int]bool{}
			if m.input.Value() != "" {
				m.searching = true
				return m, m.doSearch()
			}
			return m, nil
		}
		if m.state == stateChannel {
			return m, nil
		}
	case " ":
		if (m.state == stateResults || m.state == stateDetail) && len(m.results) > 0 {
			if m.pinned[m.cursor] {
				delete(m.pinned, m.cursor)
			} else {
				m.pinned[m.cursor] = true
			}
			m.ensureVisible()
			return m, nil
		}
	case "a":
		if (m.state == stateResults || m.state == stateDetail) && len(m.results) > 0 {
			m.expandAll = !m.expandAll
			m.ensureVisible()
			return m, nil
		}
	case "y":
		if (m.state == stateResults || m.state == stateDetail) && len(m.results) > 0 {
			name := m.results[m.cursor].Source.Attr
			clipboard.WriteAll(name)
			return m, m.setFlash("copied: " + name)
		}
	case "e":
		if (m.state == stateResults || m.state == stateDetail) && len(m.results) > 0 {
			cmd := "nix-env -iA nixpkgs." + m.results[m.cursor].Source.Attr
			clipboard.WriteAll(cmd)
			return m, m.setFlash("copied: " + cmd)
		}
	case "p":
		if (m.state == stateResults || m.state == stateDetail) && len(m.results) > 0 {
			cmd := "nix profile install nixpkgs#" + m.results[m.cursor].Source.Attr
			clipboard.WriteAll(cmd)
			return m, m.setFlash("copied: " + cmd)
		}
	case "r":
		if (m.state == stateResults || m.state == stateDetail) && len(m.results) > 0 {
			name := m.results[m.cursor].Source.Attr
			c := exec.Command("nix-shell", "-p", name)
			return m, tea.ExecProcess(c, func(err error) tea.Msg { return shellMsg{err: err} })
		}
	case "o":
		if (m.state == stateResults || m.state == stateDetail) && len(m.results) > 0 {
			hp := homepage(m.results[m.cursor].Source)
			if hp != "" {
				exec.Command("xdg-open", hp).Start()
				return m, m.setFlash("opened: " + hp)
			}
		}
	case "c":
		if (m.state == stateResults || m.state == stateDetail) && !m.searching {
			alt := m.altChannel
			if alt == "" {
				if m.channel == "unstable" {
					alt = "25.11"
				} else {
					alt = "unstable"
				}
			}
			m.channel, m.altChannel = alt, m.channel
			m.results = nil
			m.total = 0
			m.cursor = 0
			m.scroll = 0
			m.expanded = -1
			m.pinned = map[int]bool{}
			if m.input.Value() != "" {
				m.searching = true
				m.state = stateResults
				return m, m.doSearch()
			}
			m.state = stateInput
			m.input.Focus()
			return m, textinput.Blink
		}
	case "/", "tab":
		m.input.Focus()
		m.state = stateInput
		return m, textinput.Blink
	case "1":
		if m.state != stateInput && m.state != stateHelp && len(m.results) > 0 {
			m.state = stateResults
			m.input.Blur()
			if m.expanded < 0 {
				m.expanded = m.cursor
			}
			m.ensureVisible()
			return m, nil
		}
	case "2":
		if m.state != stateInput && m.state != stateHelp && len(m.results) > 0 {
			m.state = stateDetail
			m.input.Blur()
			m.ensureVisible()
			return m, nil
		}
	}

	if m.state == stateInput {
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		return m, cmd
	}
	return m, nil
}
func (m *model) setFlash(msg string) tea.Cmd {
	m.flash = msg
	return tea.Tick(2*time.Second, func(time.Time) tea.Msg { return flashMsg{} })
}

func (m *model) ensureVisible() {
	rh := m.listHeight()
	if rh < 1 {
		rh = 1
	}
	if m.cursor < m.scroll {
		m.scroll = m.cursor
	}
	if m.cursor >= m.scroll+rh {
		m.scroll = m.cursor - rh + 1
	}
}

func (m model) listHeight() int {
	h := m.height - 6
	if h < 3 {
		h = 3
	}
	return h
}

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
	line := border.Render("╭") + tStyle.Render(titleText) + border.Render(strings.Repeat("─", fill)) + mutedStyle.Render(counterText) + border.Render("╮")
	return line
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
	if lipgloss.Width(s) <= maxW {
		return s
	}
	r := []rune(s)
	for i := len(r); i > 0; i-- {
		c := string(r[:i])
		if lipgloss.Width(c) <= maxW-1 {
			return c + "…"
		}
	}
	return "…"
}
func (m model) View() string {
	if m.width == 0 {
		return "loading..."
	}
	if m.state == stateHelp {
		return m.viewHelp()
	}

	var b strings.Builder

	channel := "channel: " + m.channel
	if m.state == stateChannel {
		channel = "channel: " + lipgloss.NewStyle().Foreground(colorBorderFocused).Bold(true).Render(m.channel)
		if m.altChannel != "" {
			channel += mutedStyle.Render("  " + m.altChannel)
		}
		channel += mutedStyle.Render("  h/l switch")
	} else if m.altChannel != "" {
		channel += mutedStyle.Render("  (" + m.altChannel + ")")
	}
	topLeft := titleStyle.Render("nixava")
	topGap := m.width - lipgloss.Width(topLeft) - lipgloss.Width(channel) - 2
	if topGap < 1 {
		topGap = 1
	}
	b.WriteString(" " + topLeft + strings.Repeat(" ", topGap) + channel + " ")
	b.WriteString("\n")

	prompt := mutedStyle.Render(" > ")
	if m.state == stateInput {
		prompt = lipgloss.NewStyle().Foreground(colorBorderFocused).Render(" > ")
	}
	b.WriteString(prompt)
	b.WriteString(m.input.View())
	b.WriteString("\n")

	mainH := m.height - 3
	if mainH < 6 {
		mainH = 6
	}
	listW := m.width * 2 / 5
	if listW < 28 {
		listW = 28
	}
	if listW > m.width-24 {
		listW = m.width / 2
	}
	detailW := m.width - listW
	if detailW < 20 {
		detailW = 20
		listW = m.width - detailW
	}

	listFocused := m.state == stateResults
	detailFocused := m.state == stateDetail

	listLines := m.renderList(listW, mainH, listFocused)
	detailLines := m.renderDetailPanel(detailW, mainH, detailFocused)

	for i := 0; i < mainH; i++ {
		ll := ""
		dl := ""
		if i < len(listLines) {
			ll = listLines[i]
		}
		if i < len(detailLines) {
			dl = detailLines[i]
		}
		b.WriteString(ll)
		b.WriteString(dl)
		if i < mainH-1 {
			b.WriteString("\n")
		}
	}

	b.WriteString("\n")
	b.WriteString(m.statusLine())
	return b.String()
}
func (m model) statusLine() string {
	left := ""
	if m.flash != "" {
		left = " " + lipgloss.NewStyle().Foreground(colorGreen).Bold(true).Render(m.flash)
	} else if len(m.results) > 0 {
		left = mutedStyle.Render(fmt.Sprintf(" %d/%d  %dms", len(m.results), m.total, m.elapsed.Milliseconds()))
		if m.loadingMore {
			left += mutedStyle.Render("  loading...")
		}
	} else if m.searching {
		left = mutedStyle.Render(" searching...")
	} else if m.err != nil {
		left = " " + errStyle.Render(trunc(fmt.Sprintf("%v", m.err), max(10, m.width-10)))
	}
	hints := "enter:search  1:results  2:detail  ?:help  esc:quit"
	if m.state == stateResults {
		hints = "/:search  j/k:move  2:detail  c:channel  y:copy  p:profile  r:shell  o:open  ?:help"
	} else if m.state == stateDetail {
		hints = "/:search  1:results  c:channel  y:copy  p:profile  r:shell  o:open  ?:help"
	}
	right := mutedStyle.Render(hints + " ")
	gap := m.width - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		gap = 1
	}
	return left + strings.Repeat(" ", gap) + right
}

func (m model) renderList(width, height int, focused bool) []string {
	innerH := height - 2
	if innerH < 1 {
		innerH = 1
	}
	counter := ""
	if len(m.results) > 0 {
		counter = fmt.Sprintf("%d/%d", m.cursor+1, m.total)
	} else if m.total > 0 {
		counter = fmt.Sprintf("0/%d", m.total)
	}
	lines := make([]string, 0, height)
	lines = append(lines, panelTop(width, "1 packages", counter, focused))

	contentW := width - 4
	if contentW < 10 {
		contentW = 10
	}

	if m.searching && len(m.results) == 0 {
		lines = append(lines, panelLine(width, " "+mutedStyle.Render("searching..."), focused))
		for len(lines) < height-1 {
			lines = append(lines, panelLine(width, "", focused))
		}
		lines = append(lines, panelBottom(width, "j/k move  enter details", focused))
		return lines
	}

	if len(m.results) == 0 {
		msg := "type and press enter"
		if m.input.Value() != "" && !m.searching {
			msg = "no results"
		}
		lines = append(lines, panelLine(width, " "+mutedStyle.Render(msg), focused))
		for len(lines) < height-1 {
			lines = append(lines, panelLine(width, "", focused))
		}
		lines = append(lines, panelBottom(width, "", focused))
		return lines
	}

	for i := 0; i < innerH; i++ {
		idx := m.scroll + i
		if idx >= len(m.results) {
			lines = append(lines, panelLine(width, "", focused))
			continue
		}
		p := m.results[idx].Source
		selected := idx == m.cursor
		mark := "  "
		if selected {
			mark = lipgloss.NewStyle().Foreground(colorBorderFocused).Bold(true).Render("> ")
		}
		pin := " "
		if m.pinned[idx] {
			pin = lipgloss.NewStyle().Foreground(colorLabel).Render("*")
		}
		name := p.Attr
		ver := p.Version
		if ver == "" {
			ver = "?"
		}
		nameMax := contentW - len(ver) - 5
		if nameMax < 8 {
			nameMax = 8
		}
		name = trunc(name, nameMax)
		space := contentW - 2 - 1 - len(name) - 1 - len(ver)
		if space < 1 {
			space = 1
		}
		line := mark + pin + nameStyle.Render(name) + strings.Repeat(" ", space) + verStyle.Render(ver)
		if selected && focused {
			line = mark + pin + lipgloss.NewStyle().Foreground(colorTitle).Bold(true).Render(name) + strings.Repeat(" ", space) + verStyle.Render(ver)
		}
		lines = append(lines, panelLine(width, " "+line, focused))
	}

	hint := "j/k move  enter toggle  space pin"
	lines = append(lines, panelBottom(width, hint, focused))
	return lines
}
func (m model) renderDetailPanel(width, height int, focused bool) []string {
	innerH := height - 2
	if innerH < 1 {
		innerH = 1
	}
	lines := make([]string, 0, height)
	lines = append(lines, panelTop(width, "2 detail", "", focused))

	contentW := width - 4
	if contentW < 10 {
		contentW = 10
	}

	if len(m.results) == 0 || m.cursor < 0 || m.cursor >= len(m.results) {
		lines = append(lines, panelLine(width, " "+mutedStyle.Render("no package selected"), focused))
		for len(lines) < height-1 {
			lines = append(lines, panelLine(width, "", focused))
		}
		lines = append(lines, panelBottom(width, "", focused))
		return lines
	}

	p := m.results[m.cursor].Source
	query := m.input.Value()

	add := func(s string) {
		if len(lines)-1 < innerH {
			lines = append(lines, panelLine(width, " "+s, focused))
		}
	}
	addPlain := func(s string) {
		if len(lines)-1 < innerH {
			lines = append(lines, panelLine(width, " "+mutedStyle.Render(trunc(s, contentW)), focused))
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
		ws := wrap(value, avail)
		for i, w := range ws {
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
				indent := strings.Repeat(" ", lipgloss.Width(prefix))
				lines = append(lines, panelLine(width, " "+indent+v, focused))
			}
		}
	}

	name := hl(p.Attr, query)
	ver := verStyle.Render(nvl(p.Version, "?"))
	tag := ""
	if exactMatch(p, query) {
		tag = "  " + lipgloss.NewStyle().Foreground(colorGreen).Bold(true).Render("*")
	}
	lines = append(lines, panelLine(width, " "+name+"  "+ver+tag, focused))

	desc := nvl(p.Description, "-")
	addWrap("", hlPlain(desc, query), lipgloss.NewStyle(), false)
	add("")

	if ld := longDesc(p); ld != "" {
		avail := contentW
		for _, w := range wrap(ld, avail) {
			if len(lines)-1 >= innerH {
				break
			}
			addPlain(w)
		}
		add("")
	}

	if len(p.Programs) > 0 {
		terms := strings.Fields(strings.ToLower(query))
		var matched, rest []string
		for _, prog := range p.Programs {
			if matchesAny(prog, terms) {
				matched = append(matched, hlPlain(prog, query))
			} else {
				rest = append(rest, prog)
			}
		}
		progs := append(matched, rest...)
		addWrap(labelStyle.Render("programs")+"  ", strings.Join(progs, "  "), lipgloss.NewStyle(), false)
	}
	if hp := homepage(p); hp != "" {
		addWrap(labelStyle.Render("home")+"      ", hp, lipgloss.NewStyle(), false)
	}
	if lic := licenseLine(p); lic != "" {
		addWrap(labelStyle.Render("license")+"   ", lic, lipgloss.NewStyle(), false)
	}
	add("")
	addWrap(labelStyle.Render("install")+"   ", "nix profile install nixpkgs#"+p.Attr, mutedStyle, true)
	addWrap(labelStyle.Render("env")+"       ", "nix-env -iA nixpkgs."+p.Attr, mutedStyle, true)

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
		{"1 / 2", "results / detail"},
		{"/", "search"},
		{"enter", "search"},
		{"j/k", "move in results"},
		{"c", "switch channel"},
		{"y", "copy name"},
		{"p", "copy nix profile"},
		{"e", "copy nix-env"},
		{"r", "nix-shell -p"},
		{"o", "open homepage"},
		{"space", "pin"},
		{"a", "expand all"},
		{"esc", "back / clear / quit"},
		{"q", "quit"},
		{"?", "toggle help"},
	}
	for _, r := range rows {
		b.WriteString(fmt.Sprintf("  %s %s\n", keyStyle.Render(fmt.Sprintf("%-12s", r.k)), r.d))
	}
	b.WriteString("\n")
	b.WriteString(mutedStyle.Render("  ? or esc to close"))
	b.WriteString("\n")

	used := strings.Count(b.String(), "\n")
	for i := used; i < m.height-1; i++ {
		b.WriteString("\n")
	}
	return b.String()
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
	if query == "" {
		return s
	}
	re := queryRe(query)
	if re == nil {
		return s
	}
	return re.ReplaceAllStringFunc(s, func(m string) string {
		return hlStyle.Render(m)
	})
}

func hlPlain(s, query string) string {
	return hl(s, query)
}

func wrap(s string, max int) []string {
	if max <= 0 || len(s) <= max {
		return []string{s}
	}
	words := strings.Fields(s)
	var lines []string
	cur := ""
	for _, w := range words {
		switch {
		case cur == "":
			cur = w
		case len(cur)+1+len(w) <= max:
			cur += " " + w
		default:
			lines = append(lines, cur)
			cur = w
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return lines
}

func trunc(s string, max int) string {
	if max <= 0 || len(s) <= max {
		return s
	}
	if max <= 3 {
		return s[:max]
	}
	return s[:max-3] + "..."
}

func nvl(s, fb string) string {
	if s == "" {
		return fb
	}
	return s
}

func homepage(p Package) string {
	switch v := p.Homepage.(type) {
	case []any:
		if len(v) > 0 {
			if s, ok := v[0].(string); ok {
				return s
			}
		}
	case string:
		return v
	}
	return ""
}

func licenseLine(p Package) string {
	if len(p.Licenses) == 0 {
		return ""
	}
	out := make([]string, 0, len(p.Licenses))
	for _, l := range p.Licenses {
		switch {
		case l.Raw != "":
			out = append(out, l.Raw)
		case l.SpdxID != "":
			out = append(out, l.SpdxID)
		case l.FullName != "":
			out = append(out, l.FullName)
		}
	}
	return strings.Join(out, ", ")
}

var htmlTagRe = regexp.MustCompile("<[^>]*>")

func stripHTML(s string) string {
	s = strings.TrimPrefix(s, "<rendered-html>")
	s = strings.TrimSuffix(s, "</rendered-html>")
	s = htmlTagRe.ReplaceAllString(s, "")
	s = strings.Join(strings.Fields(s), " ")
	return strings.TrimSpace(s)
}

func longDesc(p Package) string {
	if p.LongDesc == "" {
		return ""
	}
	s := stripHTML(p.LongDesc)
	if s == p.Description {
		return ""
	}
	return s
}

func exactMatch(p Package, query string) bool {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return false
	}
	if strings.ToLower(p.Attr) == q || strings.ToLower(p.Pname) == q {
		return true
	}
	for _, prog := range p.Programs {
		if strings.ToLower(prog) == q {
			return true
		}
	}
	return false
}

func matchesAny(s string, terms []string) bool {
	ls := strings.ToLower(s)
	for _, t := range terms {
		if t != "" && strings.Contains(ls, t) {
			return true
		}
	}
	return false
}

func run(channel, query string) error {
	p := tea.NewProgram(newModel(channel, query), tea.WithAltScreen())
	_, err := p.Run()
	return err
}
