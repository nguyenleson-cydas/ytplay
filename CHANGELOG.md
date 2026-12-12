# Changelog

What changed in each release of ytplay. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/).

## [0.3.0] - 2026-12-12

### Added

- `?` lists every key.
- `ytplay --help` and `ytplay --version`.

### Changed

- A playlist link starts with its first 50 songs and loads the rest 50 at a time as the
  queue runs low, then goes on into a Mix. A playlist of 4774 songs took 32 s to start,
  now 1.9 s.
- The search box uses the terminal theme's colors, like the rest of ytplay: its prompt
  and cursor were light gray, unreadable on a light theme.
- Every help row fits in 80 columns; `?` lists the keys left out.
- ytplay needs mpv 0.33 or newer.

### Fixed

- mpv quits when ytplay does, even when ytplay is killed or its terminal closes. It used
  to keep running in the background and leave a socket file in `$TMPDIR`.
- ytplay starts on mpv's slow first launch after an install, instead of failing with
  "mpv did not open its control socket".
- When mpv stops, the error says why.
- A network error while finding more songs no longer ends the music: ytplay tries again
  every 30 s.
- A missing mpv or yt-dlp says what to install.
- An mpv error, such as "cannot get audio unit latency" after switching headphones, goes
  away once the song plays on past it.
- The lyrics header, the queue header and the search results no longer get wider than a
  narrow terminal, which moved the rows the mouse clicks on.

## [0.2.0] - 2026-12-10

### Added

- Lyrics of the song playing: press `l`. They come from the video's own subtitles or from
  [LRCLIB](https://lrclib.net), and the line being sung lights up when they are timed.

### Fixed

- The install links point at leson-dev/ytplay.

## [0.1.0] - 2026-12-10

The first release.

### Added

- Search YouTube from the terminal, or play a link. mpv plays the audio through yt-dlp.
- A full-screen player: the song playing, a search box, the results and the up-next queue.
  Keys and the mouse both work: click a song to play it, click or drag the progress bar
  to seek, scroll the lists.
- A song plays on into its YouTube Mix, and more songs are added as the queue runs out.
- Edit the queue: `d` removes a song, `Shift+↑` `Shift+↓` or `K` `J` move it.
- On macOS the song shows in Now Playing, with its artwork and media keys.
- A curl installer for macOS and Linux, which installs mpv and yt-dlp with Homebrew.

### Fixed

- ytplay starts on a fresh Linux, which has no `~/.cache` folder.

[0.3.0]: https://github.com/leson-dev/ytplay/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/leson-dev/ytplay/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/leson-dev/ytplay/releases/tag/v0.1.0
