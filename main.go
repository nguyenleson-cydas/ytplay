// ytplay streams the audio of a YouTube video in the terminal.
// It needs yt-dlp and mpv in PATH.
package main

import (
	"bufio"
	_ "embed"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

//go:embed ytplay.lua
var mpvScript []byte

// ANSI styles for the terminal UI.
const (
	bold  = "\033[1m"
	dim   = "\033[2m"
	cyan  = "\033[36m"
	reset = "\033[0m"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: ytplay <youtube-url | search words>")
		os.Exit(2)
	}
	target := strings.Join(os.Args[1:], " ")
	if !strings.HasPrefix(target, "http://") && !strings.HasPrefix(target, "https://") {
		var err error
		if target, err = search(target); err != nil {
			fail(err)
		}
		if target == "" {
			return
		}
	}
	fmt.Println(dim + "space pause · ←/→ seek 5s · ↑/↓ seek 1m · </> previous/next song · q quit" + reset)
	if err := play(target); err != nil {
		fail(err)
	}
}

// search shows the top 10 results for query and returns the URL the user picks, or "" to quit.
func search(query string) (string, error) {
	fmt.Printf("%sSearching YouTube for %q…%s\n\n", dim, query, reset)
	cmd := exec.Command("yt-dlp", "--flat-playlist",
		"--print", "%(id)s\t%(duration_string|live)s\t%(channel,uploader|)s\t%(title)s", "ytsearch10:"+query)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("search: %w", err)
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if lines[0] == "" {
		return "", fmt.Errorf("no results for %q", query)
	}
	var ids []string
	for i, line := range lines {
		f := strings.SplitN(line, "\t", 4) // id, duration, channel, title
		ids = append(ids, f[0])
		fmt.Printf("%s%3d%s  %s%s%s\n     %s%s · %s%s\n", cyan, i+1, reset, bold, f[3], reset, dim, f[1], strings.TrimSpace(f[2]), reset)
	}

	fmt.Println()
	in := bufio.NewScanner(os.Stdin)
	for {
		fmt.Printf("%sPick a song (1-%d), Enter to quit:%s ", bold, len(ids), reset)
		if !in.Scan() || strings.TrimSpace(in.Text()) == "" {
			return "", nil
		}
		if n, err := strconv.Atoi(strings.TrimSpace(in.Text())); err == nil && n >= 1 && n <= len(ids) {
			return "https://www.youtube.com/watch?v=" + ids[n-1], nil
		}
	}
}

// videoID matches the 11-character id in the usual YouTube URL forms.
var videoID = regexp.MustCompile(`(?:[?&]v=|youtu\.be/|/shorts/|/live/|/embed/)([\w-]{11})`)

// play runs mpv on the terminal; mpv fetches the best audio through yt-dlp and
// also feeds the macOS Now Playing widget (title, channel, artwork, media keys).
func play(url string) error {
	dir, err := os.UserCacheDir()
	if err != nil {
		return err
	}
	script := filepath.Join(dir, "ytplay.lua")
	if err := os.WriteFile(script, mpvScript, 0o644); err != nil {
		return err
	}
	args := []string{"--no-video", "--script=" + script,
		"--script-opts=ytdl_hook-all_formats=no",                                  // load only the chosen audio stream
		"--ytdl-raw-options-append=parse-metadata=%(artist,uploader)s:%(artist)s", // Now Playing shows the channel when there is no artist
		"--ytdl-raw-options-append=yes-playlist=",                                 // play the URL's list, not only its video
		// Terminal UI: hide mpv's track lists and logs (errors still show); print a
		// header per song, then a status line with a progress bar under it.
		"--msg-level=all=error,statusline=status,term-msg=info",
		`--term-playing-msg=\n\e[1m♪ ${media-title}\e[0m\n  \e[2m${metadata/by-key/artist:} · song ${playlist-pos-1}/${playlist-count}\e[0m`,
		`--term-status-msg=  ${?pause==no:\e[36m▶\e[0m}${?pause==yes:⏸}  ${time-pos} / ${duration}`,
		"--term-osd-bar", "--term-osd-bar-chars= ━●─ ",
	}
	// A video without a list plays on into its YouTube Mix: the songs autoplay would pick next.
	if m := videoID.FindStringSubmatch(url); m != nil && !strings.Contains(url, "list=") {
		url = "https://www.youtube.com/watch?v=" + m[1] + "&list=RD" + m[1]
	}
	// A Mix never ends: uncapped, yt-dlp pages through ~700 songs (~30 s) before anything plays.
	if strings.Contains(url, "list=RD") {
		args = append(args, "--ytdl-raw-options-append=playlist-items=:50")
	}
	cmd := exec.Command("mpv", append(args, url)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("mpv: %w", err)
	}
	return nil
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "ytplay:", err)
	os.Exit(1)
}
