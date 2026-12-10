package main

import (
	"encoding/json"
	"fmt"
	"strings"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

var (
	faint  = lipgloss.NewStyle().Faint(true)
	strong = lipgloss.NewStyle().Bold(true)
	accent = lipgloss.NewStyle().Foreground(lipgloss.Color("6"))
	errorS = lipgloss.NewStyle().Foreground(lipgloss.Color("1"))
	box    = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("8")).Padding(0, 1)
)

// Screen rows the mouse handler needs. View draws: the player box (rows 0-5,
// bar on its 4th line), a blank row, the search row, a blank row, the results.
const (
	barRow     = 4
	searchRow  = 7
	resultsRow = 9
)

type startMsg struct{}

type searchDone struct {
	query   string
	results []result
	err     error
}

type model struct {
	p     *player
	arg   string // command-line words or URL, handled at start
	input textinput.Model
	spin  spinner.Model
	width int
	fatal string

	query     string
	results   []result
	cursor    int
	searching bool
	searchErr string

	// What mpv reports.
	title, artist   string
	pos, dur        float64
	paused, loading bool
	idle            bool
	plPos, plCount  int
	playErr         string
	pending         string // title of the picked song while it loads; mpv only knows its URL then

	dragging bool
	dragFrac float64
}

func newModel(p *player, arg string) model {
	in := textinput.New()
	in.Prompt = "Search: "
	in.Placeholder = "song, artist or YouTube link"
	return model{p: p, arg: arg, input: in, width: 80, idle: true,
		spin: spinner.New(spinner.WithSpinner(spinner.MiniDot), spinner.WithStyle(accent))}
}

func (m model) Init() tea.Cmd {
	return tea.Batch(m.p.next(), m.spin.Tick, func() tea.Msg { return startMsg{} })
}

// submit plays a URL, or searches YouTube for anything else.
func (m model) submit(q string) (model, tea.Cmd) {
	q = strings.TrimSpace(q)
	if q == "" {
		return m, nil
	}
	m.input.Blur()
	if isURL(q) {
		m.p.play(q)
		return m, nil
	}
	m.query, m.searching, m.searchErr = q, true, ""
	return m, func() tea.Msg {
		r, err := search(q)
		return searchDone{q, r, err}
	}
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case startMsg:
		if m.arg == "" {
			return m, m.input.Focus()
		}
		if !isURL(m.arg) {
			m.input.SetValue(m.arg)
		}
		return m.submit(m.arg)

	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.input.SetWidth(msg.Width - 2 - len(m.input.Prompt))

	case searchDone:
		if msg.query != m.query { // an older search finished after a newer one started
			return m, nil
		}
		m.searching, m.cursor = false, 0
		if msg.err != nil {
			m.results, m.searchErr = nil, msg.err.Error()
		} else {
			m.results = msg.results
		}

	case mpvMsg:
		switch msg.Event {
		case "property-change":
			m.setProp(msg.Name, msg.Data)
		case "start-file":
			m.loading, m.playErr, m.pos, m.dur = true, "", 0, 0
		case "file-loaded":
			m.loading, m.pending = false, ""
		case "end-file":
			if msg.Reason == "error" {
				m.loading, m.pending = false, ""
			}
		case "log-message":
			if m.playErr == "" { // the first error is the cause, later ones are fallout
				m.playErr = strings.TrimSpace(msg.Text)
			}
		}
		return m, m.p.next()

	case mpvExited:
		m.fatal = "mpv stopped unexpectedly"
		return m, tea.Quit

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		return m, cmd

	case tea.KeyPressMsg:
		return m.key(msg)

	case tea.MouseClickMsg:
		return m.click(msg.Mouse())

	case tea.MouseMotionMsg:
		if m.dragging {
			m.dragFrac = m.barFrac(msg.Mouse().X)
		}

	case tea.MouseReleaseMsg:
		if m.dragging {
			m.dragging = false
			m.p.send("seek", m.dragFrac*m.dur, "absolute")
		}

	default: // cursor blink
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		return m, cmd
	}
	return m, nil
}

// setProp stores a property mpv reported; no data means the property is unavailable.
func (m *model) setProp(name string, data json.RawMessage) {
	switch name {
	case "time-pos":
		m.pos = 0
		json.Unmarshal(data, &m.pos)
	case "duration":
		m.dur = 0
		json.Unmarshal(data, &m.dur)
	case "pause":
		json.Unmarshal(data, &m.paused)
	case "media-title":
		m.title = ""
		json.Unmarshal(data, &m.title)
	case "metadata/by-key/artist":
		m.artist = ""
		json.Unmarshal(data, &m.artist)
	case "playlist-pos-1":
		json.Unmarshal(data, &m.plPos)
	case "playlist-count":
		json.Unmarshal(data, &m.plCount)
	case "idle-active":
		json.Unmarshal(data, &m.idle)
	}
}

func (m model) key(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	if k == "ctrl+c" {
		return m, tea.Quit
	}
	if m.input.Focused() {
		switch k {
		case "enter":
			return m.submit(m.input.Value())
		case "esc", "tab", "down":
			m.input.Blur()
			return m, nil
		}
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		return m, cmd
	}
	switch k {
	case "q":
		return m, tea.Quit
	case "/": // new search
		m.input.Reset()
		return m, m.input.Focus()
	case "tab": // edit the last search
		m.input.CursorEnd()
		return m, m.input.Focus()
	case "up", "k":
		m.cursor = max(m.cursor-1, 0)
	case "down", "j":
		m.cursor = min(m.cursor+1, len(m.results)-1)
	case "enter":
		if len(m.results) > 0 && !m.searching {
			m = m.playResult(m.cursor)
		}
	case "space":
		m.p.send("cycle", "pause")
	case "left":
		m.p.send("seek", -5)
	case "right":
		m.p.send("seek", 5)
	case "n", ">":
		m.p.send("playlist-next")
	case "p", "<":
		m.p.send("playlist-prev")
	}
	return m, nil
}

func (m model) click(mo tea.Mouse) (tea.Model, tea.Cmd) {
	if mo.Button != tea.MouseLeft {
		return m, nil
	}
	x0, w := m.barSpan()
	switch {
	case mo.Y == barRow && mo.X >= x0 && mo.X < x0+w && m.dur > 0:
		m.dragging, m.dragFrac = true, m.barFrac(mo.X)
	case mo.Y == barRow && mo.X < x0: // play/pause icon and time
		m.p.send("cycle", "pause")
	case mo.Y == searchRow:
		return m, m.input.Focus()
	case !m.searching && mo.Y >= resultsRow && mo.Y < resultsRow+len(m.results):
		m.input.Blur()
		m = m.playResult(mo.Y - resultsRow)
	}
	return m, nil
}

func (m model) playResult(i int) model {
	m.cursor, m.pending = i, m.results[i].title
	m.p.play(watchURL(m.results[i].id))
	return m
}

// clock formats seconds as m:ss or h:mm:ss.
func clock(sec float64) string {
	s := int(sec)
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// shownPos is the playback position, or where the bar is being dragged to.
func (m model) shownPos() float64 {
	if m.dragging {
		return m.dragFrac * m.dur
	}
	return m.pos
}

// barSpan returns the screen column where the progress bar starts and its width.
// The bar line is: icon(2) space time space bar space duration, inside border+padding (2 each side).
func (m model) barSpan() (x0, w int) {
	t := max(len(clock(m.shownPos())), len(clock(m.dur)))
	return 2 + 2 + 1 + t + 1, max(m.width-4-5-2*t, 1)
}

// barFrac converts a screen column on the bar to a fraction of the song.
func (m model) barFrac(x int) float64 {
	x0, w := m.barSpan()
	return min(max(float64(x-x0)/float64(max(w-1, 1)), 0), 1)
}

func (m model) View() tea.View {
	inner := m.width - 4

	// Player box.
	title, sub, status := faint.Render("Nothing playing"), faint.Render("Search for a song below"), ""
	if !m.idle {
		title = strong.Render("♪ " + m.title)
		if m.pending != "" {
			title = strong.Render("♪ " + m.pending)
		}
		sub = faint.Render(fmt.Sprintf("%s · song %d/%d", m.artist, m.plPos, m.plCount))
	}
	if m.loading {
		sub = m.spin.View() + faint.Render(" Loading…")
	}
	if m.playErr != "" {
		status = errorS.Render(m.playErr)
	}
	icon := accent.Render("▶ ")
	if m.paused {
		icon = "❚❚"
	}
	_, w := m.barSpan()
	t := max(len(clock(m.shownPos())), len(clock(m.dur)))
	frac := 0.0
	if m.dur > 0 {
		frac = min(m.shownPos()/m.dur, 1)
	}
	k := int(frac * float64(w-1))
	bar := accent.Render(strings.Repeat("━", k)+"●") + faint.Render(strings.Repeat("─", w-k-1))
	barLine := fmt.Sprintf("%s %*s %s %*s", icon, t, clock(m.shownPos()), bar, t, clock(m.dur))
	lines := []string{title, sub, status, barLine}
	for i, l := range lines {
		lines[i] = ansi.Truncate(l, inner, "…")
	}
	var b strings.Builder
	b.WriteString(box.Width(m.width).Render(strings.Join(lines, "\n")))

	// Search and results.
	b.WriteString("\n\n " + m.input.View() + "\n\n")
	switch {
	case m.searching:
		b.WriteString(" " + m.spin.View() + faint.Render(fmt.Sprintf(" Searching YouTube for %q…", m.query)))
	case m.searchErr != "":
		b.WriteString(" " + errorS.Render(m.searchErr))
	case len(m.results) == 0:
		b.WriteString(faint.Render(" Type a song, an artist or a YouTube link, then press Enter."))
	default:
		for i, r := range m.results {
			meta := ansi.Truncate(r.duration+" · "+r.channel, 30, "…")
			tw := max(m.width-5-lipgloss.Width(meta), 10)
			name := ansi.Truncate(r.title, tw, "…")
			name += strings.Repeat(" ", max(tw-lipgloss.Width(name), 0))
			marker := "  "
			if i == m.cursor && !m.input.Focused() {
				marker, name = accent.Render("▸ "), strong.Render(name)
			}
			b.WriteString(" " + marker + name + "  " + faint.Render(meta) + "\n")
		}
	}

	help := "↑↓ pick · enter play · space pause · ←→ seek (or drag the bar) · n/p next/prev · / search · q quit"
	if m.input.Focused() {
		help = "enter search · esc back to the list · ctrl+c quit"
	}
	b.WriteString("\n" + faint.Render(" "+ansi.Truncate(help, m.width-2, "…")))

	v := tea.NewView(b.String())
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	v.WindowTitle = "ytplay"
	if !m.idle {
		v.WindowTitle = m.title + " · ytplay"
	}
	return v
}
