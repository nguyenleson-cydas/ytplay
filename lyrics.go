package main

import (
	"encoding/json"
	"fmt"
	"html"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// lyricLine is one line of lyrics, sung at the given second, or -1 when the
// lyrics are not timed.
type lyricLine struct {
	at   float64
	text string
}

type lyrics struct {
	lines  []lyricLine // none: no lyrics found
	source string      // where they come from, shown with them
	err    error
}

type lyricsDone struct {
	id string
	l  lyrics
}

var web = &http.Client{Timeout: 15 * time.Second}

// findLyrics finds the lyrics of a YouTube video. Its own subtitles come first
// when they are in the song's language, as they are timed to this very video.
// Then LRCLIB (lrclib.net), timed only when its recording lasts as long as the
// video: music videos often add an intro.
func findLyrics(id string) lyrics {
	out, err := ytdlp("--no-warnings", "-j", watchURL(id))
	if err != nil {
		return lyrics{err: err}
	}
	var v struct {
		Title, Channel, Language string
		Duration                 float64
		Subtitles                map[string][]struct{ Ext, URL string }
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return lyrics{err: err}
	}
	delete(v.Subtitles, "live_chat")
	for lang, formats := range v.Subtitles {
		// The track in the song's language; the others are translations. When
		// YouTube does not know the language, a lone track is the lyrics.
		if lang != v.Language && !strings.HasPrefix(lang, v.Language+"-") && (v.Language != "" || len(v.Subtitles) > 1) {
			continue
		}
		for _, f := range formats {
			if f.Ext != "vtt" {
				continue
			}
			body, err := get(f.URL)
			if err != nil {
				return lyrics{err: err}
			}
			if lines := parseVTT(body); len(lines) > 0 {
				return lyrics{lines: lines, source: "the video's subtitles"}
			}
		}
	}

	body, err := get("https://lrclib.net/api/search?q=" + url.QueryEscape(searchTerms(v.Title)))
	if err != nil {
		return lyrics{err: err}
	}
	var found []struct {
		TrackName, ArtistName, PlainLyrics, SyncedLyrics string
		Duration                                         float64
	}
	if err := json.Unmarshal([]byte(body), &found); err != nil {
		return lyrics{err: err}
	}
	about := " " + words(v.Title+" "+v.Channel) + " "
	plain := ""
	for _, f := range found {
		// The search also finds look-alikes: keep songs the video names, artist included.
		track, artist := words(f.TrackName), strings.Fields(words(f.ArtistName))
		if track == "" || len(artist) == 0 ||
			!strings.Contains(about, " "+track+" ") || !strings.Contains(about, " "+artist[0]+" ") {
			continue
		}
		if f.SyncedLyrics != "" && math.Abs(f.Duration-v.Duration) <= 3 {
			return lyrics{lines: parseLRC(f.SyncedLyrics), source: "LRCLIB"}
		}
		if plain == "" {
			plain = strings.TrimSpace(f.PlainLyrics)
		}
	}
	if plain == "" {
		return lyrics{}
	}
	var lines []lyricLine
	for _, l := range strings.Split(plain, "\n") {
		lines = append(lines, lyricLine{-1, strings.TrimSpace(l)})
	}
	return lyrics{lines: lines, source: "LRCLIB, not timed"}
}

func get(u string) (string, error) {
	req, err := http.NewRequest("GET", u, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "ytplay") // LRCLIB asks apps to name themselves
	resp, err := web.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s: %s", req.URL.Host, resp.Status)
	}
	b, err := io.ReadAll(resp.Body)
	return string(b), err
}

// titleNoise is what YouTube titles add around a song's name: notes in
// brackets, "Official Music Video" and the like, separators.
var titleNoise = regexp.MustCompile(`(?i)[(\[【].*?[)\]】]|\b(official|music|video|mv|m/v|audio|lyrics?|visuali[sz]er|hd|4k|ep)\b|[|\-–—_/"']`)

// searchTerms turns a video title into the artist and song words to search for.
func searchTerms(title string) string {
	return strings.Join(strings.Fields(titleNoise.ReplaceAllString(title, " ")), " ")
}

// words lowercases s and keeps its letters and digits, one space between words.
func words(s string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r)
	}), " ")
}

var (
	vttCue  = regexp.MustCompile(`^(?:(\d+):)?(\d+):(\d+\.\d+) -->`)
	lrcLine = regexp.MustCompile(`^\[(\d+):(\d+(?:\.\d+)?)\](.*)`)
	markup  = regexp.MustCompile(`<[^>]*>`)
)

// parseVTT reads the cues of WebVTT subtitles, a line of lyrics per line of text.
func parseVTT(s string) []lyricLine {
	var lines []lyricLine
	at, inCue := 0.0, false
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimSpace(l)
		if m := vttCue.FindStringSubmatch(l); m != nil {
			at, inCue = seconds(m[1], m[2], m[3]), true
		} else if l == "" {
			inCue = false
		} else if inCue {
			lines = append(lines, lyricLine{at, html.UnescapeString(markup.ReplaceAllString(l, ""))})
		}
	}
	return lines
}

// parseLRC reads "[mm:ss.xx] text" lines; empty ones mark instrumental breaks.
func parseLRC(s string) []lyricLine {
	var lines []lyricLine
	for _, l := range strings.Split(s, "\n") {
		if m := lrcLine.FindStringSubmatch(strings.TrimSpace(l)); m != nil {
			lines = append(lines, lyricLine{seconds(m[1], m[2]), strings.TrimSpace(markup.ReplaceAllString(m[3], ""))})
		}
	}
	return lines
}

// seconds adds up clock parts, most significant first: ("1", "02.5") is 62.5.
func seconds(parts ...string) float64 {
	t := 0.0
	for _, p := range parts {
		n, _ := strconv.ParseFloat(p, 64) // an hour part may be empty
		t = t*60 + n
	}
	return t
}
