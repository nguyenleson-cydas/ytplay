// ytplay is a terminal YouTube music player: search, play the audio through
// mpv, keep going into YouTube's Mix, show the lyrics, and control it with
// keys or the mouse.
// It needs yt-dlp and mpv in PATH.
package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"runtime/debug"
	"strings"

	tea "charm.land/bubbletea/v2"
)

const usage = `Usage:
  ytplay                 open, then search
  ytplay <words>         search YouTube right away
  ytplay <YouTube link>  play a song or a playlist
  ytplay --version       print the version

In ytplay, press ? to see the keys.`

func main() {
	if len(os.Args) == 2 {
		switch os.Args[1] {
		case "-h", "--help":
			fmt.Println(usage)
			return
		case "-v", "--version":
			info, _ := debug.ReadBuildInfo()
			fmt.Println("ytplay", info.Main.Version)
			return
		}
	}
	for _, dep := range []string{"mpv", "yt-dlp"} {
		if _, err := exec.LookPath(dep); err != nil {
			fail(fmt.Errorf("%s is not installed: install it with `brew install %s` or your package manager", dep, dep))
		}
	}
	p, err := startPlayer()
	if err != nil {
		fail(err)
	}
	final, err := tea.NewProgram(newModel(p, strings.Join(os.Args[1:], " "))).Run()
	mpvSaid := p.close()
	if err != nil {
		fail(err)
	}
	if m, ok := final.(model); ok && m.fatal != "" {
		if mpvSaid != "" {
			m.fatal += ": " + mpvSaid
		}
		fail(errors.New(m.fatal))
	}
}

type result struct{ id, duration, channel, title string }

// search returns the top 10 YouTube results for query.
func search(query string) ([]result, error) {
	results, err := ytList("ytsearch10:"+query, ":50")
	if err == nil && len(results) == 0 {
		err = fmt.Errorf("no results for %q", query)
	}
	return results, err
}

// ytList lists the videos of a YouTube search, playlist or Mix in the range
// items, such as ":50" or "51:100"; a range past the end of the list has none.
func ytList(target, items string) ([]result, error) {
	out, err := ytdlp("--flat-playlist", "-I", items,
		"--print", "%(id)s\t%(duration_string|live)s\t%(channel,uploader|)s\t%(title)s", target)
	if err != nil {
		return nil, err
	}
	var results []result
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if f := strings.SplitN(line, "\t", 4); len(f) == 4 {
			results = append(results, result{f[0], f[1], strings.TrimSpace(f[2]), f[3]})
		}
	}
	return results, nil
}

// ytdlp runs yt-dlp and returns its output; when it fails, the error is the
// last line it printed, which says why.
func ytdlp(args ...string) ([]byte, error) {
	out, err := exec.Command("yt-dlp", args...).Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) && len(exit.Stderr) > 0 {
		lines := strings.Split(strings.TrimSpace(string(exit.Stderr)), "\n")
		return nil, errors.New(lines[len(lines)-1])
	}
	return out, err
}

// videoID matches the 11-character id in the usual YouTube URL forms.
var videoID = regexp.MustCompile(`(?:[?&]v=|youtu\.be/|/shorts/|/live/|/embed/)([\w-]{11})`)

func watchURL(id string) string { return "https://www.youtube.com/watch?v=" + id }

func isURL(s string) bool { return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") }

func fail(err error) {
	fmt.Fprintln(os.Stderr, "ytplay:", err)
	os.Exit(1)
}
