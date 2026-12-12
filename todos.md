# TODOs

What ytplay should do better.
Bugs first, then the basics a music player is expected to have, then ideas.

## Bugs and rough edges

- [x] **mpv keeps running after ytplay is killed.** `main.go` stops mpv only when the
  TUI exits normally. Closing the terminal or `kill` leaves mpv idle in the background,
  and its socket stays in `$TMPDIR`. Seen on 2026-12-12.
- [x] **A failed start hides mpv's reason.** `startPlayer` (`mpv.go`) runs mpv with
  `--no-terminal` and drops its output, then waits up to 10 s even when mpv has already
  exited. Show mpv's own error, and stop waiting once mpv exits.
- [x] **The Mix can stop after one network error.** A failed refill (`refillDone` in
  `ui.go`) is retried only when the playlist changes. During the last song nothing
  changes, so the music ends. Retry after a delay, or show the error.
- [x] **`ytplay --help` searches YouTube for "--help".** `main.go` treats every argument
  as search words. Add `--help` and `--version`.
- [x] **The help row is cut off on an 80-column terminal.** The queue's help line is 104
  characters, so the last keys, `q quit` included, are hidden behind "…". Add a `?` key
  that lists every key, and keep the row short.
- [x] **A long playlist link loads in full before it plays.** Only Mix links (`list=RD`)
  are capped at 50 songs (`play` in `mpv.go`). A playlist of thousands of videos is listed
  page by page first: 4774 songs took 32 s, now 1.9 s.
- [x] **A missing mpv or yt-dlp gives a bare error**, like
  `exec: "mpv": executable file not found in $PATH`. Say what to install and how.

## Missing basics

- [ ] **Volume.** No key changes it. mpv has `add volume`; show the level in the player box.
- [ ] **Add a song without replacing the queue.** Picking a search result replaces the
  whole queue with that song's Mix. Add "play next" and "add to the end" keys;
  `appendSongs` in `mpv.go` already adds songs to the end.
- [ ] **Shuffle and repeat.** mpv has `playlist-shuffle`, `loop-file` and `loop-playlist`.
- [ ] **More search results.** Search shows the top 10 (`ytsearch10:` in `main.go`), with
  no way to see more.
- [ ] **Remember between runs.** The queue, the last search and the songs played are lost
  on quit. Save them, so a restart can resume and show recent songs.
- [ ] **Media keys on Linux.** Now Playing and media keys work on macOS only. Linux needs
  MPRIS, for example the mpv-mpris script.

## Lyrics

- [ ] **Lyrics are slow to show.** `findLyrics` runs `yt-dlp -j` for each song, a few
  seconds before anything appears. Fetch the next song's lyrics while this one plays.
- [ ] **Shift the timing by hand.** LRCLIB lyrics are timed only when the recording is
  within 3 s of the video's length. Music videos with an intro fall back to untimed lyrics;
  keys to shift the timing would let them follow the song.
- [ ] **Songs with a translated or romanized title miss LRCLIB.** A match needs the track
  name and the artist's first word to appear in the video's title or channel.

## Ideas

- [x] Color match with the terminal theme.
- [ ] **Hint to update yt-dlp.** YouTube changes often break older yt-dlp versions. When
  yt-dlp fails, the error could suggest `brew upgrade yt-dlp`.
- [ ] **Saved playlists or favorites.**
- [ ] **Config file:** starting volume, seek step, keys.
- [ ] **Windows.** Needs mpv's named pipe in place of the Unix socket, and an installer.
