package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// fakeYtdlp puts a yt-dlp in PATH that prints out, prints errOut on stderr and
// exits with code. It returns the arguments of the fake's last run.
func fakeYtdlp(t *testing.T, out, errOut string, code int) (args func() []string) {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "yt-dlp")
	files := map[string]string{
		bin + ".out": out,
		bin + ".err": errOut,
		bin:          fmt.Sprintf("#!/bin/sh\nprintf '%%s\\n' \"$@\" > \"$0.args\"\ncat \"$0.out\"\ncat \"$0.err\" >&2\nexit %d\n", code),
	}
	for path, s := range files {
		if err := os.WriteFile(path, []byte(s), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return func() []string {
		b, err := os.ReadFile(bin + ".args")
		if err != nil {
			t.Fatal(err)
		}
		return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	}
}

func TestVideoID(t *testing.T) {
	for _, u := range []string{
		"https://www.youtube.com/watch?v=jNQXAC9IVRw",
		"https://music.youtube.com/watch?list=PL123&v=jNQXAC9IVRw",
		"https://youtu.be/jNQXAC9IVRw?si=abc",
		"https://www.youtube.com/shorts/jNQXAC9IVRw",
		"https://www.youtube.com/live/jNQXAC9IVRw",
		"https://www.youtube.com/embed/jNQXAC9IVRw",
	} {
		if m := videoID.FindStringSubmatch(u); m == nil || m[1] != "jNQXAC9IVRw" {
			t.Errorf("videoID in %s: got %v, want jNQXAC9IVRw", u, m)
		}
	}
	if m := videoID.FindStringSubmatch("https://www.youtube.com/playlist?list=PL123"); m != nil {
		t.Errorf("a playlist link has no video id, got %v", m)
	}
}

func TestYtList(t *testing.T) {
	args := fakeYtdlp(t, "aaaaaaaaaaa\t3:45\tSinger \tA song\twith a tab\nnot a result\nbbbbbbbbbbb\tlive\t\tLive radio\n", "", 0)
	got, err := ytList("https://www.youtube.com/watch?v=aaaaaaaaaaa&list=RDaaaaaaaaaaa", ":50")
	if err != nil {
		t.Fatal(err)
	}
	want := []result{
		{"aaaaaaaaaaa", "3:45", "Singer", "A song\twith a tab"},
		{"bbbbbbbbbbb", "live", "", "Live radio"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("results: got %q, want %q", got, want)
	}
	a := args()
	if !slices.Contains(a, "--flat-playlist") || a[len(a)-1] != "https://www.youtube.com/watch?v=aaaaaaaaaaa&list=RDaaaaaaaaaaa" {
		t.Errorf("yt-dlp arguments: %q", a)
	}
}

func TestSearchNoResults(t *testing.T) {
	args := fakeYtdlp(t, "", "", 0)
	if _, err := search("zzz"); err == nil || err.Error() != `no results for "zzz"` {
		t.Errorf("error: %v", err)
	}
	if a := args(); a[len(a)-1] != "ytsearch10:zzz" {
		t.Errorf("yt-dlp arguments: %q", a)
	}
}

func TestYtdlpErrorIsItsLastLine(t *testing.T) {
	fakeYtdlp(t, "", "WARNING: something minor\nERROR: [youtube] xyz: Video unavailable\n", 1)
	if _, err := ytdlp("-j", "xyz"); err == nil || err.Error() != "ERROR: [youtube] xyz: Video unavailable" {
		t.Errorf("error: %v", err)
	}
}
