package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// The keys the tests press, by the names the app matches.
var keyNames = map[string]tea.Key{
	"enter": {Code: tea.KeyEnter}, "esc": {Code: tea.KeyEscape}, "tab": {Code: tea.KeyTab},
	"space": {Code: tea.KeySpace, Text: " "}, "backspace": {Code: tea.KeyBackspace},
	"up": {Code: tea.KeyUp}, "down": {Code: tea.KeyDown}, "left": {Code: tea.KeyLeft}, "right": {Code: tea.KeyRight},
	"shift+up": {Code: tea.KeyUp, Mod: tea.ModShift}, "shift+down": {Code: tea.KeyDown, Mod: tea.ModShift},
}

// press sends key presses to the model, letters as typed.
func press(t *testing.T, m model, keys ...string) (model, tea.Cmd) {
	t.Helper()
	var cmd tea.Cmd
	for _, k := range keys {
		key, ok := keyNames[k]
		if !ok {
			key = tea.Key{Code: []rune(k)[0], Text: k}
		}
		msg := tea.KeyPressMsg(key)
		if msg.String() != k {
			t.Fatalf("the test's key %q reads as %q", k, msg.String())
		}
		m, cmd = update(m, msg)
	}
	return m, cmd
}

func update(m model, msg tea.Msg) (model, tea.Cmd) {
	next, cmd := m.Update(msg)
	return next.(model), cmd
}

// id is the YouTube id of song n in the tests.
func id(n int) string { return fmt.Sprintf("id%09d", n) }

// playlist is mpv reporting a queue of n songs with song cur playing.
func playlist(n, cur int) mpvMsg {
	var q []queueItem
	for i := range n {
		q = append(q, queueItem{ID: i + 1, Title: fmt.Sprintf("Song %d", i), Filename: watchURL(id(i)), Current: i == cur})
	}
	data, _ := json.Marshal(q)
	return mpvMsg{Event: "property-change", Name: "playlist", Data: data}
}

// queued is a model showing a queue of n songs with song cur playing.
func queued(n, cur int) (model, *sentConn) {
	p, sent := fakePlayer()
	m, _ := update(newModel(p, ""), playlist(n, cur))
	m.showQueue, m.idle = true, false
	return m, sent
}

func TestQueueCursorFollowsNewSongs(t *testing.T) {
	m, _ := queued(8, 0)
	m, _ = press(t, m, "j", "j", "j")
	if m, _ = update(m, playlist(8, 0)); m.qcursor != 3 {
		t.Errorf("the same song still playing moved the cursor to %d", m.qcursor)
	}
	m.lyricTop = 4
	if m, _ = update(m, playlist(8, 1)); m.qcursor != 1 || m.lyricTop != 0 {
		t.Errorf("the next song: cursor %d, lyrics at %d; want 1, 0", m.qcursor, m.lyricTop)
	}
	m, _ = press(t, m, "j", "j", "j", "j", "j", "j", "j", "j")
	if m.qcursor != 7 {
		t.Errorf("the cursor went past the end: %d", m.qcursor)
	}
	if m, _ = update(m, playlist(3, 1)); m.qcursor != 2 {
		t.Errorf("a shorter queue left the cursor at %d", m.qcursor)
	}
}

func TestQueueKeys(t *testing.T) {
	m, sent := queued(5, 0)
	m, _ = press(t, m, "j", "j", "K")
	sent.wantSent(t, `["playlist-move",2,1]`)
	m, _ = press(t, m, "shift+down")
	sent.wantSent(t, `["playlist-move",1,3]`) // mpv puts it in front of entry 3
	if m.qcursor != 2 {
		t.Errorf("the cursor did not follow the song: %d", m.qcursor)
	}
	m, _ = press(t, m, "d", "enter", "space", "left", "right", "n", "p")
	sent.wantSent(t, `["playlist-remove",2]`, `["playlist-play-index",2]`, unpause,
		`["cycle","pause"]`, `["seek",-5]`, `["seek",5]`, `["playlist-next"]`, `["playlist-prev"]`)

	m, _ = press(t, m, "k", "k", "K", "shift+up")
	m, _ = press(t, m, "j", "j", "j", "j", "J", "shift+down")
	sent.wantSent(t) // nothing moves past either end

	m.showLyrics = true
	m, _ = press(t, m, "d", "enter", "K", "J")
	sent.wantSent(t) // the queue is hidden behind the lyrics
	if m, _ = press(t, m, "l"); m.showLyrics {
		t.Error("l did not go back to the queue")
	}

	if m, _ = press(t, m, "?", "d"); m.showKeys {
		t.Error("a key did not close the list of keys")
	}
	sent.wantSent(t) // the key only closed the list

	m.showQueue = false
	press(t, m, "d")
	sent.wantSent(t) // no queue on screen to remove from
}

func TestSearchThenPlay(t *testing.T) {
	args := fakeYtdlp(t, "aaaaaaaaaaa\t3:00\tSinger\tFirst\nbbbbbbbbbbb\t4:00\tSinger\tSecond\n", "", 0)
	p, sent := fakePlayer()
	m, cmd := update(newModel(p, "son tung"), startMsg{})
	if m.input.Value() != "son tung" || !m.searching {
		t.Fatalf("the words on the command line were not searched: %q, searching %v", m.input.Value(), m.searching)
	}
	m, _ = update(m, cmd())
	if a := args(); a[len(a)-1] != "ytsearch10:son tung" || len(m.results) != 2 {
		t.Fatalf("searched %q, got %d results", a, len(m.results))
	}
	if m, _ = update(m, searchDone{query: "older search"}); len(m.results) != 2 {
		t.Error("a search that finished late replaced the results")
	}
	m, _ = press(t, m, "j", "enter")
	sent.wantSent(t, listOptions, `["loadfile","https://www.youtube.com/watch?v=bbbbbbbbbbb&list=RDbbbbbbbbbbb","replace"]`, unpause)
	if !m.showQueue || m.pending != "Second" {
		t.Errorf("after the pick: queue shown %v, title while loading %q", m.showQueue, m.pending)
	}

	m, _ = press(t, m, "/")
	if !m.input.Focused() || m.showQueue {
		t.Error("/ did not open the search")
	}
	m, _ = update(m, playlist(3, 0))
	if m, _ = press(t, m, "esc"); m.input.Focused() || !m.showQueue {
		t.Error("esc did not go back to the queue")
	}

	if m, _ = update(m, searchDone{query: m.query, err: errors.New("no results")}); m.searchErr != "no results" {
		t.Errorf("search error: %q", m.searchErr)
	}
}

func TestStartWithLink(t *testing.T) {
	p, sent := fakePlayer()
	m, _ := update(newModel(p, "https://youtu.be/aaaaaaaaaaa"), startMsg{})
	sent.wantSent(t, listOptions, mixOfAAA, unpause)
	if !m.showQueue || m.input.Value() != "" {
		t.Errorf("queue shown %v, search box %q", m.showQueue, m.input.Value())
	}
}

func TestRefill(t *testing.T) {
	m, sent := queued(10, 4)
	if m.refilling || m.refill() != nil {
		t.Error("refilled with 5 songs still to come")
	}
	m.setProp("playlist", playlist(10, 5).Data)
	args := fakeYtdlp(t, id(9)+"\t3:00\tSinger\tSong 9\nzzzzzzzzzzz\t3:00\tSinger\tNew song\n", "", 0)
	cmd := m.refill()
	if cmd == nil || !m.refilling || m.refill() != nil {
		t.Fatal("expected one refill at 4 songs to go")
	}
	m, _ = update(m, cmd())
	if a := args(); a[len(a)-1] != watchURL(id(9))+"&list=RD"+id(9) {
		t.Errorf("refilled from %q, want the Mix of the last song", a)
	}
	sent.wantSent(t, `["loadlist","memory://#EXTM3U\n#EXTINF:0,New song\nhttps://www.youtube.com/watch?v=zzzzzzzzzzz\n","append"]`)
	if m.refilling {
		t.Error("still refilling after the songs came")
	}

	m.queue[len(m.queue)-1].Filename = watchURL(id(9)) + "&list=RD" + id(9)
	if m.refill() != nil {
		t.Error("refilled while mpv is still expanding a Mix")
	}
}

func TestRefillRetries(t *testing.T) {
	m, _ := queued(10, 4)
	m.setProp("playlist", playlist(10, 9).Data) // the last song
	fakeYtdlp(t, "", "ERROR: offline\n", 1)
	cmd := m.refill()
	m, retry := update(m, cmd())
	if retry == nil || m.refilling {
		t.Fatal("a failed refill is not tried again")
	}
	if m, cmd = update(m, refillAgain{}); cmd == nil || !m.refilling {
		t.Error("the retry did not refill")
	}
}

// TestRefillPlaylist: a playlist link goes on 50 songs at a time, then into a Mix.
func TestRefillPlaylist(t *testing.T) {
	p, sent := fakePlayer()
	m, _ := update(newModel(p, playlistLink), startMsg{})
	sent.wantSent(t, listOptions, `["loadfile","`+playlistLink+`","replace"]`, unpause)
	m.setProp("playlist", playlist(50, 46).Data)

	args := fakeYtdlp(t, id(0)+"\t3:00\tSinger\tSong 0 again\n", "", 0)
	cmd := m.refill()
	m, _ = update(m, cmd())
	if a := args(); !slices.Contains(a, "51:100") || a[len(a)-1] != playlistLink {
		t.Errorf("refilled with %q, want songs 51 to 100 of the playlist", a)
	}
	sent.wantSent(t, `["loadlist","memory://#EXTM3U\n#EXTINF:0,Song 0 again\n`+watchURL(id(0))+`\n","append"]`) // repeats stay

	args = fakeYtdlp(t, "", "", 0) // the playlist is over
	cmd = m.refill()
	m, cmd = update(m, cmd())
	if a := args(); !slices.Contains(a, "101:150") || m.list != "" || cmd == nil {
		t.Fatalf("after songs %q: playlist %q, refill %v; want the Mix next", a, m.list, cmd != nil)
	}
	cmd()
	if a := args(); a[len(a)-1] != watchURL(id(49))+"&list=RD"+id(49) {
		t.Errorf("refilled from %q, want the Mix of the last song", a)
	}

	m.list = "https://www.youtube.com/playlist?list=PL456"
	m, _ = update(m, refillDone{results: []result{{id: "zzzzzzzzzzz"}}, list: playlistLink})
	sent.wantSent(t) // the songs of a playlist no longer playing
}

func TestPlayerEvents(t *testing.T) {
	m, _ := queued(3, 0)
	prop := func(name, data string) mpvMsg {
		return mpvMsg{Event: "property-change", Name: name, Data: json.RawMessage(data)}
	}
	m, _ = update(m, prop("media-title", `"A song"`))
	m, _ = update(m, prop("time-pos", `12.5`))
	m, _ = update(m, mpvMsg{Event: "log-message", Text: "first error\n"})
	m, _ = update(m, mpvMsg{Event: "log-message", Text: "fallout"})
	if m.title != "A song" || m.pos != 12.5 || m.playErr != "first error" {
		t.Errorf("title %q, position %v, error %q", m.title, m.pos, m.playErr)
	}
	if m, _ = update(m, prop("time-pos", `15`)); m.playErr == "" {
		t.Error("the error went away before the song played on")
	}
	if m, _ = update(m, prop("time-pos", `15.6`)); m.playErr != "" {
		t.Error("an error the song played on past stays on screen")
	}
	m, _ = update(m, mpvMsg{Event: "log-message", Text: "another error"})
	m, _ = update(m, prop("media-title", `null`)) // unavailable
	m, _ = update(m, mpvMsg{Event: "start-file"})
	if m.title != "" || m.pos != 0 || m.playErr != "" || !m.loading {
		t.Errorf("a new file left title %q, position %v, error %q, loading %v", m.title, m.pos, m.playErr, m.loading)
	}
	m.pending = "Picked"
	if m, _ = update(m, mpvMsg{Event: "end-file", Reason: "error"}); m.loading || m.pending != "" {
		t.Error("a file that failed still shows as loading")
	}

	m, cmd := update(m, mpvExited{})
	if m.fatal == "" || cmd() != (tea.QuitMsg{}) {
		t.Error("mpv stopping did not quit with an error")
	}
}

func TestLyricsView(t *testing.T) {
	m, _ := queued(2, 0)
	m.width, m.height, m.showLyrics = 60, 20, true
	text := func(rows []string) (s []string) {
		for _, r := range rows {
			s = append(s, strings.TrimSpace(ansi.Strip(r)))
		}
		return s
	}
	for _, c := range []struct {
		l    *lyrics
		want string
	}{
		{nil, "Looking for the lyrics…"},
		{&lyrics{err: errors.New("offline")}, "Could not get the lyrics: offline"},
		{&lyrics{}, "No lyrics found for this song."},
	} {
		m.lyrics[id(0)] = c.l
		if _, rows := m.lyricsView(); !strings.HasSuffix(text(rows)[0], c.want) {
			t.Errorf("got %q, want %q", text(rows), c.want)
		}
	}

	m.lyrics[id(0)] = &lyrics{source: "LRCLIB", lines: []lyricLine{{10, "one"}, {20, "two a"}, {20, "two b"}, {30, ""}}}
	m.pos = 21
	header, rows := m.lyricsView()
	if !strings.Contains(ansi.Strip(header), "from LRCLIB") {
		t.Errorf("header %q", ansi.Strip(header))
	}
	lit := accent.Bold(true)
	want := []string{"  " + faint.Render("one"), "  " + lit.Render("two a"), "  " + lit.Render("two b"), "  ♪"}
	if strings.Join(rows, "\n") != strings.Join(want, "\n") {
		t.Errorf("timed lyrics at 0:21:\n%q\nwant the lines of the 0:20 cue lit:\n%q", rows, want)
	}

	var long []lyricLine
	for i := range 30 {
		long = append(long, lyricLine{-1, fmt.Sprint("line ", i)})
	}
	m.lyrics[id(0)] = &lyrics{source: "LRCLIB, not timed", lines: long}
	m, _ = press(t, m, strings.Split(strings.Repeat("j", 40), "")...)
	if top, rows := 30-m.listRows(), func() []string { _, r := m.lyricsView(); return text(r) }(); m.lyricTop != top || rows[0] != fmt.Sprint("line ", top) {
		t.Errorf("scrolled to line %d, want %d, the last lines on screen", m.lyricTop, top)
	}
	if !strings.Contains(m.View().Content, "↑↓ scroll") {
		t.Error("the help does not say untimed lyrics scroll")
	}

	m, _ = update(m, playlist(2, -1))
	if _, rows := m.lyricsView(); text(rows)[0] != "Play a song to see its lyrics." {
		t.Errorf("no song playing: %q", text(rows))
	}
}

func TestFetchLyrics(t *testing.T) {
	m, _ := queued(2, 0)
	if m.fetchLyrics() != nil {
		t.Error("looked up lyrics nobody is looking at")
	}
	fakeYtdlp(t, "", "ERROR: offline\n", 1)
	m, cmd := press(t, m, "l")
	if cmd == nil || m.fetchLyrics() != nil {
		t.Fatal("expected one lookup when the lyrics open")
	}
	m, _ = update(m, cmd())
	if l := m.lyrics[id(0)]; l == nil || l.err == nil || m.fetchLyrics() == nil {
		t.Errorf("a failed lookup is not tried again: %+v", l)
	}
	m.lyrics[id(0)] = &lyrics{lines: []lyricLine{{-1, "found"}}}
	if m.fetchLyrics() != nil {
		t.Error("looked up lyrics already found")
	}
}

func TestMouse(t *testing.T) {
	m, sent := queued(5, 0)
	m.dur = 200
	x0, w := m.barSpan()
	click := func(x, y int) { m, _ = update(m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}) }

	click(x0, barRow)
	m, _ = update(m, tea.MouseMotionMsg{X: x0 + w + 10, Y: barRow})
	m, _ = update(m, tea.MouseReleaseMsg{X: x0 + w + 10, Y: barRow})
	sent.wantSent(t, `["seek",200,"absolute"]`) // dragged past the end of the bar
	click(x0+(w-1)/2, barRow)
	if m.dragFrac < 0.45 || m.dragFrac > 0.55 {
		t.Errorf("clicked the middle of the bar, got %v of the song", m.dragFrac)
	}
	m, _ = update(m, tea.MouseReleaseMsg{})

	click(2, barRow)
	sent.wantSent(t, `["seek",`+fmt.Sprint(m.dragFrac*200)+`,"absolute"]`, `["cycle","pause"]`)
	click(10, listRow+3)
	sent.wantSent(t, `["playlist-play-index",3]`, unpause)
	m, _ = update(m, tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	if m.qcursor != 1 {
		t.Errorf("the wheel moved the cursor to %d", m.qcursor)
	}
	if click(10, headerRow); !m.input.Focused() || m.showQueue {
		t.Error("a click on the header did not open the search")
	}
}

// TestViewLayout checks the rows the mouse handler counts on, and that no
// line is wider than the terminal.
func TestViewLayout(t *testing.T) {
	long := strings.Repeat("A very long song title ", 6)
	m, _ := queued(30, 3)
	m.title, m.artist, m.plPos, m.plCount, m.dur, m.pos = long, "Singer", 4, 30, 200, 50
	m.queue[3].Title = long
	m.lyrics[id(3)] = &lyrics{source: "the video's subtitles", lines: []lyricLine{{0, long}, {60, "next"}}}
	for i := range 10 {
		m.results = append(m.results, result{id(i), "1:02:03", "A channel with a long name", long})
	}
	views := map[string]func(model) model{
		"queue":   func(m model) model { m.refilling = true; return m },
		"lyrics":  func(m model) model { m.showLyrics = true; return m },
		"results": func(m model) model { m.showQueue = false; return m },
		"search":  func(m model) model { m, _ = press(t, m, "/"); return m },
		"keys":    func(m model) model { m, _ = press(t, m, "?"); return m },
	}
	for _, width := range []int{40, 53, 80, 120} {
		for name, show := range views {
			v, _ := update(show(m), tea.WindowSizeMsg{Width: width, Height: 24})
			lines := strings.Split(v.View().Content, "\n")
			if len(lines) != 24 {
				t.Errorf("%s at %d columns: %d lines, want 24", name, width, len(lines))
			}
			for i, l := range lines {
				if ansi.StringWidth(l) > width {
					t.Errorf("%s at %d columns: line %d is %d wide: %q", name, width, i, ansi.StringWidth(l), ansi.Strip(l))
				}
			}
			for _, code := range []string{"38;5;", "48;5;", "38;2;", "48;2;"} { // 256 colors, true color
				if strings.Contains(v.View().Content, code) {
					t.Errorf("%s at %d columns: a color outside the terminal theme's 16: %q", name, width, code)
				}
			}
			if help := lines[len(lines)-1]; width >= 80 && strings.Contains(help, "…") {
				t.Errorf("%s at %d columns: the help row is cut: %q", name, width, ansi.Strip(help))
			}
			if !strings.Contains(lines[barRow], "●") || ansi.Strip(lines[headerRow]) == "" || ansi.Strip(lines[listRow]) == "" {
				t.Errorf("%s at %d columns: the bar, header or list is not on the rows the mouse expects", name, width)
			}
		}
	}
}

func TestClock(t *testing.T) {
	for sec, want := range map[float64]string{0: "0:00", 61.9: "1:01", 3600: "1:00:00", 3725: "1:02:05"} {
		if got := clock(sec); got != want {
			t.Errorf("clock(%v) = %q, want %q", sec, got, want)
		}
	}
}

func TestListOffset(t *testing.T) {
	m := model{height: listRow + 2 + 5} // 5 list rows
	for _, c := range []struct{ n, cursor, want int }{
		{3, 2, 0},    // the list fits
		{20, 1, 0},   // near the top
		{20, 10, 8},  // the cursor in the middle
		{20, 19, 15}, // the end of the list at the bottom
	} {
		if got := m.listOffset(c.n, c.cursor); got != c.want {
			t.Errorf("listOffset(%d, %d) = %d, want %d", c.n, c.cursor, got, c.want)
		}
	}
}
