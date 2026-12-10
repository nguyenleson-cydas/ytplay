# A short 9:16 demo for Facebook or Instagram stories. Build it from the repo root with:
#   uv run demo/story.py
# Like demo.tape, but a narrow window, fewer steps, and a hidden Sleep at the
# end: story.py shows the end card with the repo's link over it while the song plays on.

Output demo/build/story-raw.mp4

Require ytplay

Set Shell "bash"
Set FontFamily "JetBrains Mono"
Set FontSize 28
# story.py places the 952x860 window: these less the 48 px Margin on each side.
Set Width 1048
Set Height 956
Set Padding 24
Set Margin 48
Set MarginFill "#1e1e2e"
Set BorderRadius 14
Set WindowBar Colorful
Set Theme "Catppuccin Mocha"
Set TypingSpeed 70ms

# Silent mpv while recording: story.py adds the songs from what mpv played.
Hide
Type "export PS1='❯ ' MPV_HOME=$(mktemp -d) && echo ao=null > $MPV_HOME/mpv.conf && clear"
Enter
Sleep 500ms
Show

#> Search YouTube from the terminal
Sleep 1s
Type "ytplay noi nay co anh"
Sleep 400ms
Enter
Hide
Wait+Screen@30s /▸/
Show

#> Pick a song: it plays right away
Sleep 1.2s
Down@400ms 2
Up@400ms 2
Sleep 300ms
Enter
Hide
Wait+Screen@60s /song \d+\/\d+/
Show

#> YouTube's Mix keeps it going
Sleep 3s

#> Space pauses, ←→ seek
Space
Sleep 1.2s
Space
Sleep 800ms
Right@400ms 4
Sleep 1s

#> The lyrics follow the song
Type "l"
Hide
Wait+Screen@40s /Lyrics · from/
Show
Sleep 3s
Right@600ms 2
Sleep 3s

# The end card's time.
Hide
Sleep 5s
