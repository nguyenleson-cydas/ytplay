# Demo video for ytplay. Build it from the repo root with:
#   uv run demo/build.py
# build.py records this tape with VHS, then adds the captions (the "#>" lines),
# a keycast and a soundtrack. Waits for YouTube happen while hidden, so the video skips them.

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

# Silent mpv while recording: build.py adds the sound.
Hide
Type "export PS1='❯ ' MPV_HOME=$(mktemp -d) && echo ao=null > $MPV_HOME/mpv.conf && clear"
Enter
Sleep 500ms
Show

#> ytplay · YouTube music in your terminal
Sleep 1.5s
Type "ytplay"
Sleep 600ms
Enter
Sleep 1.2s

#> Search for a song or an artist, or paste a YouTube link
Sleep 800ms
Type "son tung"
Sleep 700ms
Enter
Sleep 1.2s
Hide
Wait+Screen@30s /▸/
Show

#> Pick a result with ↑↓ and Enter
Sleep 1.8s
Down@500ms 2
Sleep 600ms
Enter
Sleep 1.5s
Hide
Wait+Screen@60s /song \d+\/\d+/
Sleep 2s
Show

#> The search steps aside for Up next: YouTube's Mix, refilled as you go
Sleep 3.5s

#> Space pauses, ←→ seek 5 seconds
Sleep 600ms
Space
Sleep 1.5s
Space
Sleep 1s
Right@300ms 6
Sleep 1.5s

#> Reorder with J/K or ⇧↑↓, remove with d
Sleep 600ms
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
Sleep 2s
Show
Sleep 2s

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

#> Built with Go, Bubble Tea, mpv and yt-dlp
Type "q"
Sleep 3s
