package main

import (
	"bufio"
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	tea "charm.land/bubbletea/v2"
)

//go:embed ytplay.lua
var mpvScript []byte

// player runs mpv in the background and drives it over mpv's JSON IPC socket.
// mpv also feeds the macOS Now Playing widget (title, channel, artwork, media keys).
type player struct {
	cmd    *exec.Cmd
	conn   net.Conn
	out    bytes.Buffer // what mpv prints: its errors, which say why it stopped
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
	// mpv quits when its end of this connection closes, so it never outlives
	// ytplay, even a ytplay that was killed.
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		return nil, err
	}
	syscall.CloseOnExec(fds[0]) // or mpv inherits ours too, and never sees it close
	syscall.CloseOnExec(fds[1]) // ExtraFiles still passes it, as fd 3
	ours, theirs := os.NewFile(uintptr(fds[0]), "mpv"), os.NewFile(uintptr(fds[1]), "mpv")
	defer ours.Close()   // conn holds its own copy
	defer theirs.Close() // mpv holds its own copy; ours would hide mpv closing it
	conn, err := net.FileConn(ours)
	if err != nil {
		return nil, err
	}
	p := &player{conn: conn, events: make(chan mpvMsg, 64)}
	p.cmd = exec.Command("mpv", "--idle=yes", "--no-video", "--msg-level=all=error",
		"--input-ipc-client=fd://3", "--script="+script,
		"--script-opts=ytdl_hook-all_formats=no") // load only the chosen audio stream
	p.cmd.ExtraFiles = []*os.File{theirs}
	p.cmd.Stdout, p.cmd.Stderr = &p.out, &p.out
	// Its own session has no terminal: mpv opens /dev/tty otherwise, even with no terminal input.
	p.cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := p.cmd.Start(); err != nil {
		conn.Close()
		return nil, err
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
	// A long playlist is as slow (4774 songs: 32 s), so lists start with 50 songs; refill adds the rest.
	if strings.Contains(url, "list=") {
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

// close quits mpv and returns what it printed, or how it ended when it printed nothing.
func (p *player) close() string {
	p.send("quit")
	err := p.cmd.Wait()
	if out := strings.TrimSpace(p.out.String()); out != "" || err == nil {
		return out
	}
	return err.Error()
}
