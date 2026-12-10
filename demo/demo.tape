# Demo video for ytplay. Build it from the repo root with:
#   uv run demo/build.py
# build.py records this tape with VHS, then adds the captions (the "#>" lines),
# a keycast, and the sound of the songs ytplay played. Waits for YouTube happen
# while hidden, so the video skips them.

Output demo/build/raw.mp4

Require ytplay

Set Shell "bash"
Set FontFamily "JetBrains Mono"
Set FontSize 22
Set Width 1600
Set Height 900
Set Padding 24
Set Margin 48
# The window's own color: build.py rounds the corners and adds the background.
Set MarginFill "#1e1e2e"
Set BorderRadius 14
Set WindowBar Colorful
Set Theme "Catppuccin Mocha"
Set TypingSpeed 80ms

# Silent mpv while recording: build.py adds the songs from what mpv played.
Hide
Type "export PS1='❯ ' MPV_HOME=$(mktemp -d) && echo ao=null > $MPV_HOME/mpv.conf && clear"
Enter
Sleep 500ms
Show

#> ytplay · YouTube music for deep work, right in your terminal
Sleep 2s
Type "ytplay"
Sleep 600ms
Enter
Sleep 1.2s

#> No thumbnails, no feed, no browser tab: just search
Sleep 800ms
Type "noi nay co anh"
Sleep 700ms
Enter
Sleep 1.2s
Hide
Wait+Screen@30s /▸/
Show

#> Pick a result with ↑↓ and Enter
Sleep 1.5s
Down@450ms 2
Up@450ms 2
Sleep 500ms
Enter
Sleep 1.5s
Hide
Wait+Screen@60s /song \d+\/\d+/
Show

#> Up next: YouTube's Mix keeps the music going
Sleep 4s

#> Space pauses, ←→ seek 5 seconds
Sleep 500ms
Space
Sleep 1.5s
Space
Sleep 1s
Right@400ms 5
Sleep 1.5s

#> The lyrics follow the song, line by line
Type "l"
Hide
Wait+Screen@40s /Lyrics · from/
Show
Sleep 5s
Right@700ms 2
Sleep 4s
Type "l"
Sleep 1s

#> Reorder with J/K or ⇧↑↓, remove with d
Sleep 400ms
Down@400ms 3
Sleep 500ms
Type@700ms "JJ"
Sleep 1s
Up@400ms 2
Sleep 500ms
Type "d"
Sleep 1.5s

#> Enter jumps to any song in the queue
Sleep 400ms
Down@400ms 2
Sleep 500ms
Enter
Sleep 1.5s
Hide
Wait+Screen@60s /song \d+\/\d+/
Show
Sleep 4s

#> Press / to search again: the music keeps playing
Sleep 600ms
Type "/"
Sleep 800ms
Type "mono"
Sleep 600ms
Enter
Sleep 1.2s
Hide
Wait+Screen@30s /▸/
Show
Sleep 2.5s

#> Esc takes you back to the queue
Sleep 400ms
Escape
Sleep 2.5s

#> Stay in the flow · built with Go, Bubble Tea, mpv and yt-dlp
Type "q"
Sleep 3s
