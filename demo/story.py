# /// script
# requires-python = ">=3.11"
# dependencies = ["numpy", "pillow"]
# ///
"""Build demo/story.mp4 from demo/story.tape: a 1080x1920 demo for Facebook or
Instagram stories, with the terminal under a title, the captions and keys
under it, the songs ytplay played, and an end card with the repo's link.

Run from the repo root:  uv run demo/story.py [--no-record]
It uses build.py's pieces; see there.
"""

import json
import subprocess
import sys

from PIL import Image, ImageDraw, ImageFilter

import build
from build import BUILD, CRUST, FPS, SURFACE, TEAL, TEXT, font

TAPE = build.DEMO / "story.tape"
W, H = 1080, 1920
# Stories put their own buttons over about 270 px at the top and 340 at the
# bottom, so all of this sits between.
LEFT, TOP, RIGHT, BOTTOM = 64, 470, 1016, 1330  # the tape's window
BAND_Y, BAND = 1340, 220  # captions and keys
S = 1.2  # captions and keys, a bit bigger than in the 16:9 demo
LINK = "github.com/leson-dev/ytplay"


def text(img, xy, words, f, fill=TEXT):
    """Centered text with a soft shadow, to read on the bright background."""
    shadow = Image.new("RGBA", img.size)
    ImageDraw.Draw(shadow).text((xy[0], xy[1] + 4), words, font=f, fill=CRUST + (150,), anchor="mm")
    img.alpha_composite(shadow.filter(ImageFilter.GaussianBlur(8)))
    ImageDraw.Draw(img).text(xy, words, font=f, fill=fill, anchor="mm")


def title(bg):
    img = Image.open(bg).convert("RGBA")
    text(img, (W / 2, 340), "ytplay", font("SFNS", 88, "Bold"))
    text(img, (W / 2, 420), "YouTube music for deep work, in your terminal", font("SFNS", 36, "Medium"))
    img.convert("RGB").save(bg)


def end_card():
    img = Image.new("RGBA", (W, H), CRUST + (242,))
    text(img, (W / 2, 740), "ytplay", font("SFNS", 136, "Bold"))
    text(img, (W / 2, 870), "YouTube music for deep work,", font("SFNS", 46, "Medium"))
    text(img, (W / 2, 932), "right in your terminal", font("SFNS", 46, "Medium"))
    f = font("SFNSMono", 46)
    half = f.getlength(LINK) / 2 + 48
    d = ImageDraw.Draw(img)
    d.rounded_rectangle((W / 2 - half, 1030, W / 2 + half, 1130), 26, fill=SURFACE, outline=TEAL, width=3)
    d.text((W / 2, 1080), LINK, font=f, fill=TEAL, anchor="mm")
    text(img, (W / 2, 1200), "for macOS and Linux", font("SFNS", 36), fill=TEXT + (190,))
    path = BUILD / "story-end.png"
    img.save(path)
    return path


def bands(captions, keys, frames):
    """The strip under the window, frame by frame, as raw RGBA."""
    keys = [k for k in keys if k[1]]
    for i in range(frames):
        now = i / FPS
        band = Image.new("RGBA", (W, BAND))
        if caption := build.caption_at(captions, now, S):
            img, below = caption
            band.alpha_composite(img, ((W - img.width) // 2, 10 + below))
        if cast := build.keycast(keys, now):
            caps, lit, alpha = cast
            img = build.faded(build.keys_image(caps, lit, S), alpha)
            band.alpha_composite(img, ((W - img.width) // 2, 120))
        yield band.tobytes()


def main():
    BUILD.mkdir(exist_ok=True)
    bg, mask = build.backdrop(W, H, (LEFT, TOP, RIGHT, BOTTOM))
    title(bg)
    card = end_card()
    raw, timing = BUILD / "story-raw.mp4", BUILD / "story-timing.json"
    log = json.loads(timing.read_text()) if "--no-record" in sys.argv else build.record(TAPE, timing)
    shown, captions, keys = build.timeline(TAPE, log["vhs"])
    length = build.video_clock(shown)(float("inf"))
    # The tape ends with a hidden Sleep: the end card, with the song playing on.
    finished = next(t for t, line in log["vhs"] if line.startswith("Creating"))
    shown.append((shown[-1][1], finished))
    video = build.video_clock(shown)
    total = video(float("inf"))
    keys = [(video(t), label) for t, label in keys if any(s <= t < e for s, e in shown)]
    captions = [(video(t), words) for t, words in captions]
    frames = float(build.run("ffprobe", "-v", "error", "-show_entries", "format=duration", "-of", "csv=p=0",
                             raw, capture_output=True, text=True).stdout)
    print(f"shown {length:.2f}s and the end card {total - length:.2f}s, recording {frames:.2f}s")
    sound = build.soundtrack(build.played(log["mpv"]), keys, shown, video, total)

    out = build.DEMO / "story.mp4"
    ffmpeg = subprocess.Popen([str(a) for a in [
        "ffmpeg", "-loglevel", "error", "-y",
        "-loop", "1", "-framerate", FPS, "-i", bg,
        "-i", raw,
        "-f", "rawvideo", "-pix_fmt", "rgba", "-s", f"{W}x{BAND}", "-framerate", FPS, "-i", "pipe:",
        "-i", sound,
        "-loop", "1", "-framerate", FPS, "-i", mask,
        "-loop", "1", "-framerate", FPS, "-i", card,
        "-filter_complex",
        f"[1]setpts=PTS*{length / frames},fps={FPS},crop={RIGHT - LEFT}:{BOTTOM - TOP}:48:48[win];"
        f"[4]format=gray[m];[win][m]alphamerge[w];"
        f"[0][w]overlay={LEFT}:{TOP}:eof_action=repeat[v];"  # the last frame stays under the end card
        f"[v][2]overlay=0:{BAND_Y}:eof_action=endall[v2];"
        f"[5]format=rgba,fade=in:st={length}:d=0.6:alpha=1[end];"
        f"[v2][end]overlay=0:0:shortest=1,format=yuv420p[out]",
        "-map", "[out]", "-map", "3:a", "-c:v", "libx264", "-crf", "18", "-preset", "slow",
        "-c:a", "aac", "-b:a", "192k", "-movflags", "+faststart", "-shortest", out,
    ]], stdin=subprocess.PIPE)
    for band in bands(captions, keys, round(total * FPS)):
        ffmpeg.stdin.write(band)
    ffmpeg.stdin.close()
    if ffmpeg.wait():
        sys.exit("ffmpeg failed")
    print(f"wrote {out}")


if __name__ == "__main__":
    main()
