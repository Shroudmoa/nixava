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
	barStyle = lipgloss.NewStyle().
			Background(lipgloss.Color("236")).
			Foreground(lipgloss.Color("252")).
			Padding(0, 1)
	selStyle = lipgloss.NewStyle().
			Background(lipgloss.Color("236"))
	nameStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("2")).
			Bold(true)
	verStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("8"))
	numStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("6"))
	progStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("5"))
	labelStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("3"))
	dimStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("8"))
	hlStyle = lipgloss.NewStyle().
		Bold(true).
		Underline(true)
)

func newModel(channel string, query string) model {
	ti := textinput.New()
	ti.Prompt = ""
	ti.Placeholder = "search packages..."
	ti.Focus()
	ti.CharLimit = 256
	ti.Width = 60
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
		m.input.Width = min(msg.Width-4, 80)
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
		if m.state == stateResults || m.state == stateChannel {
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
		if m.expanded >= 0 {
			m.expanded = -1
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
		m.state = stateInput
		m.err = nil
		return m, nil
	case "q":
		if m.state == stateResults {
			return m, tea.Quit
		}
	case "enter":
		if m.state == stateChannel {
			m.state = stateInput
			m.input.Focus()
			return m, textinput.Blink
		}
		if m.state == stateResults && len(m.results) > 0 {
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
		if m.state == stateChannel {
			return m, nil
		}
		if m.state == stateInput {
			if m.altChannel != "" {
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
			} else {
				m.state = stateInput
				m.input.Focus()
				m.expanded = -1
				return m, textinput.Blink
			}
		}
		return m, nil
	case "down", "j":
		if m.state == stateChannel {
			m.state = stateInput
			m.input.Focus()
			return m, textinput.Blink
		}
		if m.state == stateInput && len(m.results) > 0 {
			m.state = stateResults
			m.input.Blur()
			m.cursor = 0
			m.expanded = 0
			m.ensureVisible()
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
		}
		return m, nil
	case "left", "right":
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
	case " ":
		if m.state == stateResults && len(m.results) > 0 {
			if m.pinned[m.cursor] {
				delete(m.pinned, m.cursor)
			} else {
				m.pinned[m.cursor] = true
			}
			m.ensureVisible()
			return m, nil
		}
	case "a":
		if m.state == stateResults && len(m.results) > 0 {
			m.expandAll = !m.expandAll
			m.ensureVisible()
			return m, nil
		}
	case "y":
		if m.state == stateResults && len(m.results) > 0 {
			name := m.results[m.cursor].Source.Attr
			clipboard.WriteAll(name)
			return m, m.setFlash("copied: " + name)
		}
	case "e":
		if m.state == stateResults && len(m.results) > 0 {
			cmd := "nix-env -iA nixpkgs." + m.results[m.cursor].Source.Attr
			clipboard.WriteAll(cmd)
			return m, m.setFlash("copied: " + cmd)
		}
	case "p":
		if m.state == stateResults && len(m.results) > 0 {
			cmd := "nix profile install nixpkgs#" + m.results[m.cursor].Source.Attr
			clipboard.WriteAll(cmd)
			return m, m.setFlash("copied: " + cmd)
		}
	case "r":
		if m.state == stateResults && len(m.results) > 0 {
			name := m.results[m.cursor].Source.Attr
			c := exec.Command("nix-shell", "-p", name)
			return m, tea.ExecProcess(c, func(err error) tea.Msg { return shellMsg{err: err} })
		}
	case "o":
		if m.state == stateResults && len(m.results) > 0 {
			hp := homepage(m.results[m.cursor].Source)
			if hp != "" {
				exec.Command("xdg-open", hp).Start()
				return m, m.setFlash("opened: " + hp)
			}
		}
	case "c":
		if m.state == stateResults && m.altChannel != "" {
			m.state = stateChannel
			m.input.Blur()
			return m, nil
		}
	case "/", "tab":
		m.input.Focus()
		m.state = stateInput
		return m, textinput.Blink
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
	rh := m.resultsHeight()
	if m.cursor < m.scroll {
		m.scroll = m.cursor
	}
	for {
		used := m.linesFromTo(m.scroll, m.cursor)
		if used <= rh {
			break
		}
		m.scroll++
		if m.scroll > m.cursor {
			m.scroll = m.cursor
			break
		}
	}
}

func (m model) linesFromTo(from, to int) int {
	lines := 0
	for i := from; i <= to && i < len(m.results); i++ {
		if i > from {
			lines++
		}
		lines += 1 + m.descLineCount(i)
		if m.isExpanded(i) {
			lines += m.detailLineCount(i)
		}
	}
	return lines
}

func (m model) resultsHeight() int {
	h := m.height - 4
	if h < 3 {
		h = 3
	}
	return h
}

func (m model) View() string {
	if m.width == 0 {
		return "loading..."
	}
	var b strings.Builder

	left := fmt.Sprintf(" channel: %s", m.channel)
	if m.state == stateChannel {
		left = " channel: " + selStyle.Bold(true).Foreground(lipgloss.Color("6")).Render(m.channel)
		if m.altChannel != "" {
			left += "  " + dimStyle.Render(m.altChannel)
		}
		left += "  " + dimStyle.Render("left/right switch")
	} else if m.altChannel != "" {
		left += "  " + dimStyle.Render(m.altChannel)
	}
	b.WriteString(barStyle.Width(m.width).Render(left))
	b.WriteString("\n")

	if m.state == stateHelp {
		b.WriteString(m.viewHelp())
	} else {
		b.WriteString(" > ")
		b.WriteString(m.input.View())
		b.WriteString("\n")
		b.WriteString(dimStyle.Render(strings.Repeat("─", m.width)))
		b.WriteString("\n")
		b.WriteString(m.viewResults())
	}

	botLeft := ""
	if m.flash != "" {
		botLeft = " " + lipgloss.NewStyle().Foreground(lipgloss.Color("2")).Bold(true).Render(m.flash)
	} else if len(m.results) > 0 {
		botLeft = fmt.Sprintf(" %d/%d  %dms", len(m.results), m.total, m.elapsed.Milliseconds())
		if m.loadingMore {
			botLeft += "  loading..."
		}
	}
	help := " ?:help "
	hints := []string{"/:search", "c:channel", "y:copy", "r:shell", "o:open", "q:quit"}
	helpW := lipgloss.Width(help)
	leftW := lipgloss.Width(botLeft)
	available := m.width - leftW - helpW - 1
	shown := ""
	for _, h := range hints {
		cand := h + "  "
		if lipgloss.Width(cand)+lipgloss.Width(shown) <= available {
			shown += cand
		}
	}
	botRight := shown + help
	gap := m.width - leftW - lipgloss.Width(botRight)
	if gap < 1 {
		gap = 1
	}
	b.WriteString(barStyle.Padding(0, 0).Width(m.width).Render(botLeft + strings.Repeat(" ", gap) + botRight))
	return b.String()
}

func (m model) viewResults() string {
	var b strings.Builder
	rh := m.resultsHeight()

	if m.searching {
		b.WriteString(dimStyle.Render("  searching..."))
		b.WriteString("\n")
	} else if m.err != nil {
		b.WriteString(fmt.Sprintf("  error: %v\n", m.err))
	} else if len(m.results) == 0 {
		if m.input.Value() != "" {
			b.WriteString(dimStyle.Render("  no results"))
			b.WriteString("\n")
		} else {
			b.WriteString(dimStyle.Render("  type and press enter"))
			b.WriteString("\n")
		}
	} else {
		linesUsed := 0
		for i := m.scroll; i < len(m.results); i++ {
			expanded := m.isExpanded(i)
			needed := 1 + m.descLineCount(i)
			if expanded {
				needed += m.detailLineCount(i)
			}
			if i > m.scroll {
				needed++
			}
			if linesUsed+needed > rh {
				break
			}
			if i > m.scroll {
				b.WriteString(dimStyle.Render(strings.Repeat("─", m.width)))
				b.WriteString("\n")
				linesUsed++
			}

			p := m.results[i].Source
			selected := i == m.cursor
			query := m.input.Value()

			num := numStyle.Render(fmt.Sprintf("[%d]", i+1))
			name := nameStyle.Render(hl(p.Attr, query))
			ver := verStyle.Render(nvl(p.Version, "?"))
			tag := ""
			if exactMatch(p, query) {
				tag = "  " + lipgloss.NewStyle().Foreground(lipgloss.Color("2")).Bold(true).Render("*")
			}

			line1 := fmt.Sprintf(" %s %s  %s%s", num, name, ver, tag)
			rawDesc := nvl(p.Description, "-")
			indent := "      "
			avail := m.width - len(indent) - 1
			var descLines []string
			if expanded && len(rawDesc) > avail {
				for _, wl := range wrap(rawDesc, avail) {
					descLines = append(descLines, indent+hlPlain(wl, query))
				}
			} else {
				descLines = []string{indent + hlPlain(trunc(rawDesc, avail), query)}
			}

			if selected {
				bg := "\033[48;5;236m"
				pad1 := m.width - lipgloss.Width(line1)
				if pad1 < 0 {
					pad1 = 0
				}
				line1 = bg + line1 + strings.Repeat(" ", pad1) + "\033[0m"
				for di, dl := range descLines {
					pad := m.width - lipgloss.Width(dl)
					if pad < 0 {
						pad = 0
					}
					descLines[di] = bg + dl + strings.Repeat(" ", pad) + "\033[0m"
				}
			}

			b.WriteString(line1)
			b.WriteString("\n")
			for _, dl := range descLines {
				b.WriteString(dl)
				b.WriteString("\n")
			}
			linesUsed += 1 + m.descLineCount(i)

			if expanded {
				b.WriteString(m.renderDetail(i))
				linesUsed += m.detailLineCount(i)
			}
		}
	}

	lines := strings.Count(b.String(), "\n")
	for i := lines; i < rh; i++ {
		b.WriteString("\n")
	}
	return b.String()
}

func (m model) viewHelp() string {
	var b strings.Builder
	title := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("6"))
	key := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("2"))
	b.WriteString("\n")
	b.WriteString(title.Render("  keys"))
	b.WriteString("\n\n")
	rows := []struct{ k, d string }{
		{"enter", "search / toggle details"},
		{"space", "pin details"},
		{"a", "expand all"},
		{"j/k", "move"},
		{"left/right", "switch channel"},
		{"c", "channel selector"},
		{"/ tab", "focus input"},
		{"y", "copy name"},
		{"e", "copy nix-env"},
		{"p", "copy nix profile"},
		{"r", "nix-shell -p"},
		{"o", "open homepage"},
		{"esc", "back / clear / quit"},
		{"q", "quit"},
		{"?", "toggle help"},
	}
	for _, r := range rows {
		b.WriteString(fmt.Sprintf("%s %s\n", key.Render(fmt.Sprintf("  %-12s", r.k)), r.d))
	}
	b.WriteString("\n")
	b.WriteString(dimStyle.Render("  ? or esc to close"))
	b.WriteString("\n")

	used := strings.Count(b.String(), "\n")
	total := m.height - 2
	for i := used; i < total; i++ {
		b.WriteString("\n")
	}
	return b.String()
}

func (m model) isExpanded(idx int) bool {
	return m.expandAll || idx == m.expanded || m.pinned[idx]
}

func (m model) renderDetail(idx int) string {
	if idx < 0 || idx >= len(m.results) {
		return ""
	}
	p := m.results[idx].Source
	var b strings.Builder
	indent := "       "

	if ld := longDesc(p); ld != "" {
		avail := m.width - len(indent) - 1
		for _, wl := range wrap(ld, avail) {
			b.WriteString(fmt.Sprintf("%s%s\n", indent, dimStyle.Render(wl)))
		}
	}
	if len(p.Programs) > 0 {
		query := m.input.Value()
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
		b.WriteString(fmt.Sprintf("%s%s  %s\n", indent, progStyle.Render("programs"), strings.Join(progs, "  ")))
	}
	if hp := homepage(p); hp != "" {
		b.WriteString(fmt.Sprintf("%s%s      %s\n", indent, labelStyle.Render("home"), hp))
	}
	if lic := licenseLine(p); lic != "" {
		b.WriteString(fmt.Sprintf("%s%s   %s\n", indent, labelStyle.Render("license"), lic))
	}
	b.WriteString(fmt.Sprintf("%s%s\n", indent, dimStyle.Render("nix profile install nixpkgs#"+p.Attr)))
	b.WriteString(fmt.Sprintf("%s%s\n", indent, dimStyle.Render("nix-env -iA nixpkgs."+p.Attr)))
	return b.String()
}

func (m model) descLineCount(idx int) int {
	if !m.isExpanded(idx) || m.width <= 7 {
		return 1
	}
	desc := nvl(m.results[idx].Source.Description, "-")
	avail := m.width - 6 - 1
	if avail <= 0 || len(desc) <= avail {
		return 1
	}
	return len(wrap(desc, avail))
}

func (m model) detailLineCount(idx int) int {
	if idx < 0 || idx >= len(m.results) {
		return 0
	}
	p := m.results[idx].Source
	lines := 2
	if ld := longDesc(p); ld != "" {
		avail := m.width - 7 - 1
		if avail > 0 {
			lines += len(wrap(ld, avail))
		}
	}
	if len(p.Programs) > 0 {
		lines++
	}
	if homepage(p) != "" {
		lines++
	}
	if licenseLine(p) != "" {
		lines++
	}
	return lines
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
