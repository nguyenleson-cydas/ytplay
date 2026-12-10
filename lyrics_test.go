package main

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

// serveWeb answers every request of get with h, whatever the host.
func serveWeb(t *testing.T, h http.HandlerFunc) {
	old := web
	web = &http.Client{Transport: handlerTransport{h}}
	t.Cleanup(func() { web = old })
}

type handlerTransport struct{ h http.Handler }

func (tr handlerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	w := httptest.NewRecorder()
	tr.h.ServeHTTP(w, r)
	return w.Result(), nil
}

func TestParseVTT(t *testing.T) {
	vtt := `WEBVTT
Kind: captions
Language: vi

1
00:00:01.500 --> 00:00:04.000 align:start position:0%
first <c>line</c> &amp; more
second line

01:02:03.250 --> 01:02:05.000
late line

NOTE not a cue
`
	want := []lyricLine{{1.5, "first line & more"}, {1.5, "second line"}, {3723.25, "late line"}}
	if got := parseVTT(vtt); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestParseLRC(t *testing.T) {
	lrc := "[ar:Singer]\n[00:12.50] first line\n[01:02]<00:01.00>word\n[02:00.00]\n"
	want := []lyricLine{{12.5, "first line"}, {62, "word"}, {120, ""}}
	if got := parseLRC(lrc); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestSeconds(t *testing.T) {
	for _, c := range []struct {
		parts []string
		want  float64
	}{
		{[]string{"1", "02.5"}, 62.5},
		{[]string{"", "01", "00.0"}, 60},
		{[]string{"1", "00", "00"}, 3600},
	} {
		if got := seconds(c.parts...); got != c.want {
			t.Errorf("seconds%q = %v, want %v", c.parts, got, c.want)
		}
	}
}

func TestWords(t *testing.T) {
	if got := words("Sơn Tùng M-TP | Nơi Này Có Anh!"); got != "sơn tùng m tp nơi này có anh" {
		t.Errorf("got %q", got)
	}
}

func TestSearchTerms(t *testing.T) {
	for title, want := range map[string]string{
		"SƠN TÙNG M-TP | NƠI NÀY CÓ ANH | OFFICIAL MUSIC VIDEO": "SƠN TÙNG M TP NƠI NÀY CÓ ANH",
		"Singer - Song (Lyrics) [4K]":                           "Singer Song",
		"Song 【MV】 Official Audio":                              "Song",
		"Singer – Song ft. Other / Visualizer":                  "Singer Song ft. Other",
	} {
		if got := searchTerms(title); got != want {
			t.Errorf("searchTerms(%q) = %q, want %q", title, got, want)
		}
	}
}

func TestFindLyrics(t *testing.T) {
	const title = `"title": "Singer - Song (Official Music Video)", "channel": "Singer Official"`
	vtt := func(lang string) string {
		return `[{"ext": "srv3", "url": "https://subs.test/` + lang + `.srv3"}, {"ext": "vtt", "url": "https://subs.test/` + lang + `.vtt"}]`
	}
	match := `{"trackName": "Song", "artistName": "Singer & Friends", "duration": 200,
		"syncedLyrics": "[00:01.00] timed line", "plainLyrics": "plain line\nsecond plain line"}`
	timed := lyrics{lines: []lyricLine{{1, "timed line"}}, source: "LRCLIB"}
	plain := lyrics{lines: []lyricLine{{-1, "plain line"}, {-1, "second plain line"}}, source: "LRCLIB, not timed"}
	fromSubs := func(lang string) lyrics {
		return lyrics{lines: []lyricLine{{2, lang + " line"}}, source: "the video's subtitles"}
	}
	for _, c := range []struct {
		name, video, lrclib string
		want                lyrics
	}{
		{"subtitles in the song's language", `"language": "vi", "duration": 200,
			"subtitles": {"en": ` + vtt("en") + `, "vi": ` + vtt("vi") + `, "live_chat": ` + vtt("chat") + `}`,
			"[]", fromSubs("vi")},
		{"regional subtitles", `"language": "en", "duration": 200, "subtitles": {"en-US": ` + vtt("en") + `, "vi": ` + vtt("vi") + `}`,
			"[]", fromSubs("en")},
		{"a lone track when the language is unknown", `"duration": 200, "subtitles": {"vi": ` + vtt("vi") + `}`,
			"[]", fromSubs("vi")},
		{"only a translation", `"language": "vi", "duration": 200, "subtitles": {"en": ` + vtt("en") + `}`,
			"[" + match + "]", timed},
		{"two tracks and the language unknown", `"duration": 200, "subtitles": {"en": ` + vtt("en") + `, "vi": ` + vtt("vi") + `}`,
			"[" + match + "]", timed},
		{"LRCLIB timed within 3 seconds", `"duration": 202.5`, "[" + match + "]", timed},
		{"LRCLIB not timed when the video is longer", `"duration": 240`, "[" + match + "]", plain},
		{"LRCLIB look-alikes skipped", `"duration": 200`, `[
			{"trackName": "Song", "artistName": "Someone Else", "duration": 200, "syncedLyrics": "[00:01.00] wrong"},
			{"trackName": "Other Song", "artistName": "Singer", "duration": 200, "syncedLyrics": "[00:01.00] wrong"},
			` + match + `]`, timed},
		{"nothing found", `"duration": 200`, "[]", lyrics{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			fakeYtdlp(t, "{"+title+", "+c.video+"}", "", 0)
			serveWeb(t, func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.Host == "subs.test" && strings.HasSuffix(r.URL.Path, ".vtt"):
					lang := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/"), ".vtt")
					w.Write([]byte("WEBVTT\n\n00:00:02.000 --> 00:00:04.000\n" + lang + " line\n"))
				case r.Host == "lrclib.net" && r.URL.Path == "/api/search":
					if q, ua := r.URL.Query().Get("q"), r.UserAgent(); q != "Singer Song" || ua != "ytplay" {
						t.Errorf("LRCLIB asked for %q by %q", q, ua)
					}
					w.Write([]byte(c.lrclib))
				default:
					t.Errorf("unexpected request %s", r.URL)
					http.NotFound(w, r)
				}
			})
			if got := findLyrics("aaaaaaaaaaa"); !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestFindLyricsErrors(t *testing.T) {
	fakeYtdlp(t, "", "ERROR: [youtube] aaaaaaaaaaa: Video unavailable\n", 1)
	if l := findLyrics("aaaaaaaaaaa"); l.err == nil || !strings.Contains(l.err.Error(), "Video unavailable") {
		t.Errorf("yt-dlp failing: got %+v", l)
	}

	fakeYtdlp(t, `{"title": "Singer - Song", "duration": 200}`, "", 0)
	serveWeb(t, func(w http.ResponseWriter, r *http.Request) { http.Error(w, "down", http.StatusInternalServerError) })
	if l := findLyrics("aaaaaaaaaaa"); l.err == nil || l.err.Error() != "lrclib.net: 500 Internal Server Error" {
		t.Errorf("LRCLIB failing: got %+v", l)
	}
}
