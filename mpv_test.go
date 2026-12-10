package main

import (
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"
)

// sentConn stands in for mpv's socket and keeps the commands written to it.
type sentConn struct {
	net.Conn // nil: only Write is used
	cmds     []string
}

func (c *sentConn) Write(b []byte) (int, error) {
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var m struct{ Command []any }
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			return 0, err
		}
		var s strings.Builder // re-encoded without escaping "&", to read in tests
		enc := json.NewEncoder(&s)
		enc.SetEscapeHTML(false)
		enc.Encode(m.Command)
		c.cmds = append(c.cmds, strings.TrimSpace(s.String()))
	}
	return len(b), nil
}

// wantSent checks the commands sent to mpv since the last check.
func (c *sentConn) wantSent(t *testing.T, want ...string) {
	t.Helper()
	if !slices.Equal(c.cmds, want) {
		t.Errorf("sent to mpv:\n%s\nwant:\n%s", strings.Join(c.cmds, "\n"), strings.Join(want, "\n"))
	}
	c.cmds = nil
}

func fakePlayer() (*player, *sentConn) {
	c := &sentConn{}
	return &player{conn: c, events: make(chan mpvMsg, 64)}, c
}

const (
	mixOptions   = `["set_property","ytdl-raw-options",{"parse-metadata":"%(artist,uploader)s:%(artist)s","playlist-items":":50","yes-playlist":""}]`
	listOptions  = `["set_property","ytdl-raw-options",{"parse-metadata":"%(artist,uploader)s:%(artist)s","yes-playlist":""}]`
	unpause      = `["set_property","pause",false]`
	mixOfAAA     = `["loadfile","https://www.youtube.com/watch?v=aaaaaaaaaaa&list=RDaaaaaaaaaaa","replace"]`
	playlistLink = "https://www.youtube.com/playlist?list=PL123"
)

func TestPlay(t *testing.T) {
	for url, want := range map[string][]string{
		// A song plays on into its Mix, capped at 50 songs.
		"https://www.youtube.com/watch?v=aaaaaaaaaaa": {mixOptions, mixOfAAA, unpause},
		"https://youtu.be/aaaaaaaaaaa?si=x":           {mixOptions, mixOfAAA, unpause},
		// A link with its own list plays that list; only a Mix is capped.
		"https://www.youtube.com/watch?v=aaaaaaaaaaa&list=RDaaaaaaaaaaa": {mixOptions, mixOfAAA, unpause},
		playlistLink: {listOptions, `["loadfile","` + playlistLink + `","replace"]`, unpause},
	} {
		p, sent := fakePlayer()
		p.play(url)
		t.Log(url)
		sent.wantSent(t, want...)
	}
}

func TestAppendSongs(t *testing.T) {
	p, sent := fakePlayer()
	p.appendSongs([]result{{id: "aaaaaaaaaaa", title: "First"}, {id: "bbbbbbbbbbb", title: "Second"}})
	sent.wantSent(t, `["loadlist","memory://#EXTM3U\n#EXTINF:0,First\nhttps://www.youtube.com/watch?v=aaaaaaaaaaa\n`+
		`#EXTINF:0,Second\nhttps://www.youtube.com/watch?v=bbbbbbbbbbb\n","append"]`)
}

func TestPlayerReadsEvents(t *testing.T) {
	mpv, conn := net.Pipe()
	p := &player{conn: conn, events: make(chan mpvMsg, 8)}
	go p.read()
	go func() {
		mpv.Write([]byte(`{"request_id":0,"error":"success"}` + "\n")) // a reply, not an event
		mpv.Write([]byte(`{"event":"property-change","id":3,"name":"pause","data":true}` + "\n"))
		mpv.Write([]byte(`{"event":"end-file","reason":"error"}` + "\n"))
		mpv.Close()
	}()
	if m, ok := p.next()().(mpvMsg); !ok || m.Name != "pause" || string(m.Data) != "true" {
		t.Errorf("first message: %+v", m)
	}
	if m, ok := p.next()().(mpvMsg); !ok || m.Event != "end-file" || m.Reason != "error" {
		t.Errorf("second message: %+v", m)
	}
	if m := p.next()(); m != (mpvExited{}) {
		t.Errorf("after the socket closed: %+v", m)
	}
}

// TestRealMpv starts mpv itself, so it runs only where mpv is installed.
func TestRealMpv(t *testing.T) {
	if _, err := exec.LookPath("mpv"); err != nil || testing.Short() {
		t.Skip("needs mpv")
	}
	t.Setenv("HOME", t.TempDir()) // the cache dir for ytplay.lua, and no user mpv config
	p, err := startPlayer()
	if err != nil {
		t.Fatal(err)
	}
	timeout := time.After(10 * time.Second)
	for idle := false; !idle; {
		select {
		case m := <-p.events:
			idle = m.Name == "idle-active" && string(m.Data) == "true"
		case <-timeout:
			t.Fatal("mpv did not report that it is idle")
		}
	}
	p.close()
	if _, err := os.Stat(p.sock); !os.IsNotExist(err) {
		t.Errorf("the socket is still there: %v", err)
	}
}
