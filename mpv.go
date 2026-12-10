package main

import (
	"bufio"
	_ "embed"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

//go:embed ytplay.lua
var mpvScript []byte

// player runs mpv in the background and drives it over mpv's JSON IPC socket.
// mpv also feeds the macOS Now Playing widget (title, channel, artwork, media keys).
type player struct {
	cmd    *exec.Cmd
	conn   net.Conn
	sock   string
	events chan mpvMsg
}

// mpvMsg is one message from mpv: a property change, a playback event or an error log line.
type mpvMsg struct {
	Event  string          `json:"event"`
	Name   string          `json:"name"`
	Data   json.RawMessage `json:"data"`
	Reason string          `json:"reason"` // end-file
	Text   string          `json:"text"`   // log-message
}

// mpvExited is sent when mpv's socket closes.
type mpvExited struct{}

// observed are the mpv properties the UI shows; mpv sends an event on every change.
var observed = []string{"time-pos", "duration", "pause", "media-title",
	"metadata/by-key/artist", "playlist-pos-1", "playlist-count", "idle-active", "playlist"}

func startPlayer() (*player, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return nil, err
	}
	script := filepath.Join(dir, "ytplay.lua")
	if err := os.MkdirAll(dir, 0o755); err != nil { // ~/.cache is missing on a fresh Linux
		return nil, err
	}
	if err := os.WriteFile(script, mpvScript, 0o644); err != nil {
		return nil, err
	}
	sock := filepath.Join(os.TempDir(), fmt.Sprintf("ytplay-%d.sock", os.Getpid()))
	cmd := exec.Command("mpv", "--idle=yes", "--no-terminal", "--no-video",
		"--input-ipc-server="+sock, "--script="+script,
		"--script-opts=ytdl_hook-all_formats=no") // load only the chosen audio stream
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p := &player{cmd: cmd, sock: sock, events: make(chan mpvMsg, 64)}
	for i := 0; ; i++ { // mpv opens the socket a moment after it starts
		if p.conn, err = net.Dial("unix", sock); err == nil {
			break
		}
		if i == 100 {
			cmd.Process.Kill()
			return nil, fmt.Errorf("mpv did not open its control socket: %w", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	go p.read()
	for i, name := range observed {
		p.send("observe_property", i+1, name)
	}
	p.send("request_log_messages", "error")
	return p, nil
}

func (p *player) read() {
	sc := bufio.NewScanner(p.conn)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		var m mpvMsg
		if json.Unmarshal(sc.Bytes(), &m) == nil && m.Event != "" {
			p.events <- m
		}
	}
	close(p.events)
}

// next waits for mpv's next message.
func (p *player) next() tea.Cmd {
	return func() tea.Msg {
		if m, ok := <-p.events; ok {
			return m
		}
		return mpvExited{}
	}
}

// send runs an mpv command. Replies are not read: failures arrive as events and error logs.
func (p *player) send(args ...any) {
	b, _ := json.Marshal(map[string]any{"command": args})
	p.conn.Write(append(b, '\n'))
}

// play replaces what plays now with url. A video without a list plays on into
// its YouTube Mix: the songs YouTube's autoplay would pick next.
func (p *player) play(url string) {
	opts := map[string]string{
		"parse-metadata": "%(artist,uploader)s:%(artist)s", // Now Playing shows the channel when there is no artist
		"yes-playlist":   "",                               // play the URL's list, not only its video
	}
	if m := videoID.FindStringSubmatch(url); m != nil && !strings.Contains(url, "list=") {
		url = watchURL(m[1]) + "&list=RD" + m[1]
	}
	// A Mix never ends: uncapped, yt-dlp pages through ~700 songs (~30 s) before anything plays.
	if strings.Contains(url, "list=RD") {
		opts["playlist-items"] = ":50"
	}
	p.send("set_property", "ytdl-raw-options", opts)
	p.send("loadfile", url, "replace")
	p.send("set_property", "pause", false) // a song picked while paused should play
}

// appendSongs adds songs to the end of the queue, with their titles.
func (p *player) appendSongs(songs []result) {
	var b strings.Builder
	b.WriteString("memory://#EXTM3U\n")
	for _, r := range songs {
		fmt.Fprintf(&b, "#EXTINF:0,%s\n%s\n", r.title, watchURL(r.id))
	}
	p.send("loadlist", b.String(), "append")
}

// playIndex jumps to entry i (0-based) of the queue.
func (p *player) playIndex(i int) {
	p.send("playlist-play-index", i)
	p.send("set_property", "pause", false)
}

func (p *player) close() {
	p.send("quit")
	p.cmd.Wait()
	os.Remove(p.sock)
}
