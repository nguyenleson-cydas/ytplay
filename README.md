# ytplay

YouTube music in your terminal. Search, play, and keep listening: when you pick
a song, ytplay queues YouTube's Mix for it and adds more songs as the queue runs out.

https://github.com/user-attachments/assets/87c2f503-0757-4389-85e1-ecc66f1a078f

## Why

Music helps with deep work, and YouTube has almost every song. But the YouTube page
is made to keep you watching: thumbnails, recommendations, one more video. And if you
work in the terminal, every trip to the browser is a context switch. ytplay keeps only
the music, in the terminal you already work in: no thumbnails, no feed, no browser tab.

## Install

```sh
curl -fsSL https://raw.githubusercontent.com/leson-dev/ytplay/main/install.sh | sh
```

Works on macOS and Linux. The script puts `ytplay` in `~/.local/bin`. ytplay needs
[mpv](https://mpv.io) and [yt-dlp](https://github.com/yt-dlp/yt-dlp): the script
installs them with Homebrew if you have it, otherwise install them with your package manager.

## Use

```sh
ytplay                               # open, then search
ytplay son tung                      # search right away
ytplay https://youtu.be/jNQXAC9IVRw  # play a link
ytplay --version                     # print the version
```

| Key | Action |
| --- | --- |
| `↑` `↓` or `k` `j` | pick a song |
| `Enter` | play it |
| `Space` | pause or resume |
| `←` `→` | seek 5 seconds |
| `n` `p` | next or previous song |
| `Shift+↑` `Shift+↓` or `K` `J` | move a song in the queue |
| `d` | remove a song from the queue |
| `l` | show the lyrics, `l` again to go back |
| `/` | search again, the music keeps playing |
| `Tab` | edit the last search |
| `Esc` | back to the queue |
| `?` | show these keys |
| `q` | quit |

The mouse works too: click a song to play it, click or drag the progress bar to seek,
scroll the list. On macOS the song also shows in Now Playing, with its artwork and controls.

Lyrics come from the video's own subtitles or from [LRCLIB](https://lrclib.net). When
they are timed to the song, the line being sung lights up.

## Development

- Build from source with Go 1.26: `go install .`
- Test: `go test ./...`. The tests stand in for yt-dlp, mpv and the web, so they run offline;
  one also starts the real mpv when it is installed.
- Release: push a `v*` tag. GitHub Actions builds the binaries that `install.sh` downloads.
- Demo video: `uv run demo/build.py` records `demo/demo.tape` with [VHS](https://github.com/charmbracelet/vhs).
