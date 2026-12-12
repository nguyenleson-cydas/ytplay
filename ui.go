package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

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

// keys are the keys that ? lists, as in the README.
var keys = [][2]string{
	{"↑↓  k j", "pick a song"},
	{"enter", "play it"},
	{"space", "pause or resume"},
	{"←→", "seek 5 seconds"},
	{"n p", "next or previous song"},
	{"⇧↑ ⇧↓  K J", "move a song in the queue"},
	{"d", "remove a song from the queue"},
	{"l", "show the lyrics, l again to go back"},
	{"/", "search again, the music keeps playing"},
	{"tab", "edit the last search"},
	{"esc", "back to the queue"},
	{"q", "quit"},
}

// Screen rows the mouse handler needs. View draws: the player box (rows 0-5,
// bar on its 4th line), a blank row, the header row (search box or queue
// title), a blank row, the list (results or queue), a blank row, the help row.
const (
	barRow    = 4
	headerRow = 7
	listRow   = 9
)

type startMsg struct{}

// queueItem is one entry of mpv's playlist.
type queueItem struct {
	ID       int    `json:"id"`
	Title    string `json:"title"`
	Filename string `json:"filename"`
	Current  bool   `json:"current"` // the song playing or loading
}

type refillDone struct {
	results []result
	err     error
	list    string // the playlist they come from, "" for a Mix
}

// refillAgain retries a refill that failed.
type refillAgain struct{}

type searchDone struct {
	query   string
	results []result
	err     error
}

type model struct {
	p      *player
	arg    string // command-line words or URL, handled at start
	input  textinput.Model
	spin   spinner.Model
	width  int
	height int
	fatal  string

	showQueue bool // the queue replaces search and results until / is pressed
	queue     []queueItem
	qcursor   int
	playingID int             // queue entry that last started, so the cursor follows new songs only
	seen      map[string]bool // video ids queued this session, so refills only add new songs
	refilling bool
	list      string // the playlist link playing, whose songs from listNext on are not queued yet
	listNext  int

	showKeys bool // the list of keys replaces the list until a key is pressed

	showLyrics bool               // the lyrics of the song playing replace the list until l or esc
	lyrics     map[string]*lyrics // by video id; nil while they load
	lyricTop   int                // first line on screen of lyrics that are not timed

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
	errPos          float64 // where playErr appeared: the song playing on past it shows it was not fatal
	pending         string  // title of the picked song while it loads; mpv only knows its URL then

	dragging bool
	dragFrac float64
}

func newModel(p *player, arg string) model {
	in := textinput.New()
	in.Prompt = "Search: "
	in.Placeholder = "song, artist or YouTube link"
	// The terminal theme's colors, as in the rest of ytplay; the defaults, made
	// for a dark background, draw the prompt and cursor light gray on a light one.
	in.SetStyles(textinput.Styles{
		Focused: textinput.StyleState{Placeholder: faint},
		Blurred: textinput.StyleState{Placeholder: faint, Text: faint},
		Cursor:  textinput.CursorStyle{Color: lipgloss.NoColor{}, Shape: tea.CursorBlock, Blink: true},
	})
	return model{p: p, arg: arg, input: in, width: 80, height: 24, idle: true, seen: map[string]bool{}, lyrics: map[string]*lyrics{},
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
		m.list, m.listNext = "", 51
		if strings.Contains(q, "list=") && !strings.Contains(q, "list=RD") { // a Mix goes on by itself
			m.list = q
		}
		m.p.play(q)
		m.showQueue = true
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
		m.width, m.height = msg.Width, msg.Height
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
			if m.playErr != "" && m.pos > m.errPos+3 { // e.g. mpv losing the headphones it played on
				m.playErr = ""
			}
			if msg.Name == "playlist" {
				return m, tea.Batch(m.p.next(), m.refill(), m.fetchLyrics())
			}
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
				m.playErr, m.errPos = strings.TrimSpace(msg.Text), m.pos
			}
		}
		return m, m.p.next()

	case lyricsDone:
		m.lyrics[msg.id] = &msg.l

	case refillDone:
		m.refilling = false
		switch {
		case msg.list != m.list: // another link started while these songs loaded
			return m, nil
		case msg.err != nil: // try again: the music stops when the queue runs out
			return m, tea.Tick(30*time.Second, func(time.Time) tea.Msg { return refillAgain{} })
		case m.list != "" && len(msg.results) == 0: // the playlist is over: go on into a Mix
			m.list = ""
			cmd := m.refill()
			return m, cmd
		case m.list != "": // the playlist's own songs, repeats included
			m.listNext += 50
			m.p.appendSongs(msg.results)
			return m, nil
		}
		var fresh []result
		for _, r := range msg.results {
			if !m.seen[r.id] {
				m.seen[r.id] = true
				fresh = append(fresh, r)
			}
		}
		if len(fresh) > 0 {
			m.p.appendSongs(fresh)
		}

	case refillAgain:
		cmd := m.refill()
		return m, cmd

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

	case tea.MouseWheelMsg:
		switch msg.Mouse().Button {
		case tea.MouseWheelUp:
			m = m.move(-1)
		case tea.MouseWheelDown:
			m = m.move(1)
		}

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
	case "playlist":
		m.queue = nil
		json.Unmarshal(data, &m.queue)
		for i, it := range m.queue {
			if it.Current && it.ID != m.playingID { // a new song started: keep it in view
				m.playingID, m.qcursor, m.lyricTop = it.ID, i, 0
			}
		}
		m.qcursor = min(m.qcursor, max(len(m.queue)-1, 0))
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
		case "esc": // cancel: back to the queue if there is one
			m.input.Blur()
			m.showQueue = len(m.queue) > 0
			return m, nil
		case "tab", "down":
			m.input.Blur()
			return m, nil
		}
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		return m, cmd
	}
	if m.showKeys { // any key closes the list of keys; q still quits
		m.showKeys = false
		if k != "q" {
			return m, nil
		}
	}
	if m.showLyrics {
		switch k {
		case "l", "esc":
			m.showLyrics = false
			return m, nil
		case "enter", "d", "backspace", "delete", "shift+up", "K", "shift+down", "J":
			return m, nil // the list they act on is hidden
		}
	}
	switch k {
	case "q":
		return m, tea.Quit
	case "?":
		m.showKeys = true
	case "l":
		m.showLyrics = true
		return m, m.fetchLyrics()
	case "/": // new search
		m.showQueue, m.showLyrics = false, false
		m.input.Reset()
		return m, m.input.Focus()
	case "tab": // edit the last search
		m.showQueue, m.showLyrics = false, false
		m.input.CursorEnd()
		return m, m.input.Focus()
	case "esc":
		m.showQueue = len(m.queue) > 0
	case "up", "k":
		m = m.move(-1)
	case "down", "j":
		m = m.move(1)
	case "enter":
		if m.showQueue && len(m.queue) > 0 {
			m.p.playIndex(m.qcursor)
		} else if !m.showQueue && len(m.results) > 0 && !m.searching {
			m = m.playResult(m.cursor)
		}
	case "space":
		m.p.send("cycle", "pause")
	case "left":
		m.p.send("seek", -5)
	case "right":
		m.p.send("seek", 5)
	case "d", "backspace", "delete":
		if m.showQueue && len(m.queue) > 0 {
			m.p.send("playlist-remove", m.qcursor)
		}
	case "shift+up", "K":
		if m.showQueue && m.qcursor > 0 {
			m.p.send("playlist-move", m.qcursor, m.qcursor-1)
			m.qcursor--
		}
	case "shift+down", "J":
		if m.showQueue && m.qcursor < len(m.queue)-1 {
			m.p.send("playlist-move", m.qcursor, m.qcursor+2) // mpv moves the entry in front of index2
			m.qcursor++
		}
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
	case mo.Y == headerRow: // the search box, or the queue title: open the search
		m.showQueue, m.showLyrics, m.showKeys = false, false, false
		return m, m.input.Focus()
	case mo.Y >= listRow && mo.Y < listRow+m.listRows() && !m.showLyrics && !m.showKeys:
		n, cursor := m.listLen()
		i := m.listOffset(n, cursor) + mo.Y - listRow
		switch {
		case i >= n:
		case m.showQueue:
			m.p.playIndex(i)
		case !m.searching:
			m.input.Blur()
			m = m.playResult(i)
		}
	}
	return m, nil
}

func (m model) playResult(i int) model {
	m.cursor, m.pending, m.showQueue, m.list = i, m.results[i].title, true, ""
	m.p.play(watchURL(m.results[i].id))
	return m
}

// refill fetches the next 50 songs of the playlist playing, or else the Mix of
// the last queued song, when at most 5 songs are left, so the music goes on
// like YouTube's autoplay.
func (m *model) refill() tea.Cmd {
	cur := -1
	for i, it := range m.queue {
		if id := videoID.FindStringSubmatch(it.Filename); id != nil {
			m.seen[id[1]] = true
		}
		if it.Current {
			cur = i
		}
	}
	if m.refilling || cur < 0 || cur < len(m.queue)-5 {
		return nil
	}
	last := m.queue[len(m.queue)-1].Filename
	id := videoID.FindStringSubmatch(last)
	if id == nil || strings.Contains(last, "list=") { // the list link mpv is still expanding
		return nil
	}
	m.refilling = true
	if list, from := m.list, m.listNext; list != "" { // the rest of the playlist comes first
		return func() tea.Msg {
			r, err := ytList(list, fmt.Sprintf("%d:%d", from, from+49))
			return refillDone{r, err, list}
		}
	}
	return func() tea.Msg {
		r, err := ytList(watchURL(id[1])+"&list=RD"+id[1], ":50")
		return refillDone{r, err, ""}
	}
}

// move moves the cursor of the list on screen.
func (m model) move(d int) model {
	if m.showLyrics {
		n := 0
		if l := m.lyrics[m.playingVideo()]; l != nil {
			n = len(l.lines)
		}
		m.lyricTop = min(max(m.lyricTop+d, 0), max(n-m.listRows(), 0))
		return m
	}
	if m.showQueue {
		m.qcursor = min(max(m.qcursor+d, 0), max(len(m.queue)-1, 0))
	} else {
		m.cursor = min(max(m.cursor+d, 0), max(len(m.results)-1, 0))
	}
	return m
}

// listRows is how many list rows fit between the header and the help row.
func (m model) listRows() int { return max(m.height-listRow-2, 1) }

// listLen returns the length and cursor of the list on screen.
func (m model) listLen() (n, cursor int) {
	if m.showQueue {
		return len(m.queue), m.qcursor
	}
	if m.searching {
		return 0, 0
	}
	return len(m.results), m.cursor
}

// listOffset is the first list entry on screen: the cursor stays in the middle when the list scrolls.
func (m model) listOffset(n, cursor int) int {
	return max(min(cursor-m.listRows()/2, n-m.listRows()), 0)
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

	// Header and list: the queue, or the search box and its results.
	var header string
	var rows []string
	n, cursor := m.listLen()
	if m.showKeys {
		header = strong.Render("Keys")
		for _, k := range keys[:min(len(keys), m.listRows())] {
			rows = append(rows, "  "+strong.Render(fmt.Sprintf("%-12s", k[0]))+k[1])
		}
	} else if m.showLyrics {
		header, rows = m.lyricsView()
	} else if m.showQueue {
		header = strong.Render("Up next") + faint.Render(fmt.Sprintf(" · %d songs · / to search", len(m.queue)))
		if m.refilling {
			header += " " + m.spin.View() + faint.Render(" finding more songs…")
		}
		if m.loading && len(m.queue) <= 1 { // mpv is still expanding the Mix
			header = strong.Render("Up next") + faint.Render(" · / to search")
			rows = []string{m.spin.View() + faint.Render(" Loading suggestions…")}
		}
	} else {
		header = m.input.View()
		switch {
		case m.searching:
			rows = []string{m.spin.View() + faint.Render(fmt.Sprintf(" Searching YouTube for %q…", m.query))}
		case m.searchErr != "":
			rows = []string{errorS.Render(m.searchErr)}
		case len(m.results) == 0:
			rows = []string{faint.Render("Type a song, an artist or a YouTube link, then press Enter.")}
		}
	}
	if rows == nil {
		off := m.listOffset(n, cursor)
		for i := off; i < min(n, off+m.listRows()); i++ {
			rows = append(rows, m.listRow(i, i == cursor))
		}
	}
	rows = append(rows, make([]string, max(m.listRows()-len(rows), 0))...)
	// A line wider than the terminal wraps and moves the rows the mouse handler counts on.
	header = ansi.Truncate(header, m.width-2, "…")
	for i, r := range rows {
		rows[i] = ansi.Truncate(r, m.width-2, "…")
	}

	// Every help row fits 80 columns; ? lists the rest of the keys.
	help := "↑↓ pick · ⏎ play · space pause · l lyrics · / search · ? keys · q quit"
	switch {
	case m.showKeys:
		help = "any key to go back · q quit"
	case m.showLyrics:
		help = "l back · space pause · ←→ seek · n/p skip · ? keys · q quit"
		if l := m.lyrics[m.playingVideo()]; l != nil && len(l.lines) > 0 && l.lines[0].at < 0 {
			help = "↑↓ scroll · " + help // timed lyrics scroll themselves
		}
	case m.input.Focused():
		help = "enter search · esc cancel · ctrl+c quit"
	case !m.showQueue:
		help = "↑↓ pick · enter play · tab edit search · esc back to queue · ? keys · q quit"
	}
	b.WriteString("\n\n " + header + "\n\n " + strings.Join(rows, "\n ") + "\n\n" +
		faint.Render(" "+ansi.Truncate(help, m.width-2, "…")))

	v := tea.NewView(b.String())
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	v.WindowTitle = "ytplay"
	if !m.idle {
		v.WindowTitle = m.title + " · ytplay"
	}
	return v
}

// listRow renders entry i of the list on screen; cur marks the cursor.
func (m model) listRow(i int, cur bool) string {
	marker := "  "
	if cur && !m.input.Focused() {
		marker = accent.Render("▸ ")
	}
	if m.showQueue {
		it := m.queue[i]
		name := it.Title
		if name == "" {
			name = it.Filename
		}
		playing := ""
		if it.Current {
			playing = "  ♪"
		}
		name = ansi.Truncate(fmt.Sprintf("%2d  %s", i+1, name), m.width-5-lipgloss.Width(playing), "…") + playing
		switch {
		case playing != "":
			name = accent.Bold(true).Render(name)
		case cur:
			name = strong.Render(name)
		}
		return marker + name
	}
	r := m.results[i]
	meta := ansi.Truncate(r.duration+" · "+r.channel, 30, "…")
	tw := max(m.width-5-lipgloss.Width(meta), 10)
	name := ansi.Truncate(r.title, tw, "…")
	name += strings.Repeat(" ", max(tw-lipgloss.Width(name), 0))
	if cur && !m.input.Focused() {
		name = strong.Render(name)
	}
	return marker + name + "  " + faint.Render(meta)
}

// playingVideo is the YouTube id of the song playing or loading.
func (m model) playingVideo() string {
	for _, it := range m.queue {
		if id := videoID.FindStringSubmatch(it.Filename); it.Current && id != nil {
			return id[1]
		}
	}
	return ""
}

// fetchLyrics looks up the lyrics of the song playing while they are on
// screen, once per song unless the lookup failed.
func (m model) fetchLyrics() tea.Cmd {
	id := m.playingVideo()
	if l, ok := m.lyrics[id]; !m.showLyrics || id == "" || ok && (l == nil || l.err == nil) {
		return nil
	}
	m.lyrics[id] = nil
	return func() tea.Msg { return lyricsDone{id, findLyrics(id)} }
}

// lyricsView renders the lyrics of the song playing. Timed lyrics follow the
// song with the line being sung lit; the others scroll with ↑↓.
func (m model) lyricsView() (header string, rows []string) {
	header = strong.Render("Lyrics")
	id := m.playingVideo()
	l := m.lyrics[id]
	switch {
	case id == "":
		return header, []string{faint.Render("Play a song to see its lyrics.")}
	case l == nil:
		return header, []string{m.spin.View() + faint.Render(" Looking for the lyrics…")}
	case l.err != nil:
		return header, []string{errorS.Render("Could not get the lyrics: " + l.err.Error())}
	case len(l.lines) == 0:
		return header, []string{faint.Render("No lyrics found for this song.")}
	}
	header += faint.Render(" · from " + l.source + " · l back to the list")
	cur, top := -1, m.lyricTop
	if l.lines[0].at >= 0 {
		for i, ln := range l.lines {
			if ln.at <= m.shownPos() {
				cur = i
			}
		}
		top = m.listOffset(len(l.lines), cur)
	}
	for i := top; i < min(len(l.lines), top+m.listRows()); i++ {
		text := ansi.Truncate(l.lines[i].text, m.width-4, "…")
		if text == "" {
			text = "♪"
		}
		switch {
		case cur >= 0 && l.lines[i].at == l.lines[cur].at: // a cue can span several lines
			text = accent.Bold(true).Render(text)
		case i < cur:
			text = faint.Render(text)
		}
		rows = append(rows, "  "+text)
	}
	return header, rows
}
