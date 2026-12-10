# /// script
# requires-python = ">=3.11"
# dependencies = ["numpy", "pillow"]
# ///
"""Build demo/demo.mp4 and demo/demo.gif from demo/demo.tape.

Records the tape with VHS, puts the terminal on a 1080p background with the
tape's captions ("#>" lines) and a keycast under it, and adds the sound: the
songs ytplay played, cut and paused and sought exactly as on screen, and a key
click for every keystroke. mpv plays silently while recording; build.py
watches what it plays, then downloads those songs and lays them under the
video.

Run from the repo root:  uv run demo/build.py [--no-record]
(add --native-tls to uv if your network re-signs TLS).
--no-record reuses the last recording, to try new captions or sound quickly.
"""

import json
import re
import socket
import subprocess
import sys
import tempfile
import threading
import time
import wave
from functools import cache
from pathlib import Path

import numpy as np
from PIL import Image, ImageDraw, ImageFilter, ImageFont

DEMO = Path(__file__).resolve().parent
BUILD = DEMO / "build"
TAPE = DEMO / "demo.tape"

W, H, FPS, SR = 1920, 1080, 25, 44100  # FPS is VHS's frame rate
# The recording is 1600x900 (the tape's Width and Height) with a 48 px margin
# (Margin) around the terminal window. Only the window is kept, placed here:
VX, VY = 160, 36
LEFT, TOP, RIGHT, BOTTOM = VX + 48, VY + 48, VX + 1600 - 48, VY + 900 - 48
BAND = H - BOTTOM  # the strip under the window, for captions and keys

# Catppuccin Mocha, the tape's theme.
BASE, SURFACE, EDGE = (30, 30, 46), (49, 50, 68), (69, 71, 90)
TEXT, TEAL, CRUST = (205, 214, 244), (148, 226, 213), (17, 17, 27)

KEYS = {"Enter": "Enter", "Space": "Space", "Escape": "Esc", "Tab": "Tab", "Backspace": "⌫",
        "Up": "↑", "Down": "↓", "Left": "←", "Right": "→"}
# The lines VHS prints as it runs each tape command.
VHS_COMMAND = re.compile(r"(Output|Require|Set|Sleep|Type|Hide|Show|Wait|" + "|".join(KEYS) + r")\b")
VIDEO_ID = re.compile(r"(?:[?&]v=|youtu\.be/)([\w-]{11})")


def run(*args, **kw):
    return subprocess.run([str(a) for a in args], check=True, **kw)


def seconds(s):
    n, unit = re.fullmatch(r"([\d.]+)(ms|s)?", s).groups()
    return float(n) / (1000 if unit == "ms" else 1)


def record(tape, timing):
    """Record a tape. Returns, in wall-clock seconds, when VHS ran each
    command and what mpv played meanwhile, and keeps that in timing."""
    log = {"vhs": [], "mpv": []}
    threading.Thread(target=watch_mpv, args=(log["mpv"], time.time()), daemon=True).start()
    vhs = subprocess.Popen(["vhs", tape], cwd=DEMO.parent,  # the tape's paths start at the repo root
                           stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True)
    for line in vhs.stdout:  # VHS prints each command as it starts it
        log["vhs"].append((time.time(), line.rstrip("\n")))
    if vhs.wait():
        sys.exit("vhs failed:\n" + "\n".join(line for _, line in log["vhs"][-5:]))
    timing.write_text(json.dumps(log))
    return log


def watch_mpv(events, since):
    """Log what ytplay's mpv plays, as a second client on its IPC socket: the
    socket ytplay makes in the temp folder once the tape starts it."""
    tmp = Path(tempfile.gettempdir())
    while True:
        for path in tmp.glob("ytplay-*.sock"):
            try:
                if path.stat().st_mtime < since:
                    continue
                conn = socket.socket(socket.AF_UNIX)
                conn.connect(str(path))
            except OSError:
                continue
            for i, name in enumerate(("path", "time-pos", "pause")):
                conn.sendall(json.dumps({"command": ["observe_property", i + 1, name]}).encode() + b"\n")
            for line in conn.makefile(encoding="utf-8"):
                msg = json.loads(line)
                if msg.get("event") == "property-change":
                    events.append((time.time(), msg["name"], msg.get("data")))
            return
        time.sleep(0.05)


def timeline(tape, vhs_log):
    """The tape's run, from VHS's log: the stretches of wall-clock time the
    video shows, and the captions and keystrokes as (wall time, text). A
    keystroke has no label for words typed into the app or shell: they are on
    screen already."""
    ran = [t for t, line in vhs_log if VHS_COMMAND.match(line)]
    end = next(t for t, line in vhs_log if line.startswith("Creating"))  # printed once the tape is done
    steps, caption = [], None
    for line in tape.read_text().splitlines():
        line = line.strip()
        if line.startswith("#>"):
            caption = line[2:].strip()
        elif line and not line.startswith("#"):
            steps.append((line, caption))
            caption = None
    if len(ran) != len(steps):
        sys.exit(f"VHS ran {len(ran)} commands but {tape.name} has {len(steps)}: record it again")

    shown, captions, keys = [], [], []
    speed, showing = 0.05, None  # the tape starts hidden
    for t, (line, caption) in zip(ran, steps):
        cmd, _, arg = line.partition(" ")
        name, _, at = cmd.partition("@")
        step = seconds(at) if at else speed
        if caption:
            captions.append((t, caption))
        if name == "Set" and arg.startswith("TypingSpeed"):
            speed = seconds(arg.split()[1])
        elif name == "Hide" and showing is not None:
            shown.append((showing, t))
            showing = None
        elif name == "Show":
            showing = t
        elif name == "Type":
            text = arg.strip('"')
            keys += [(t + i * step, ch if len(text) <= 2 else None) for i, ch in enumerate(text)]
        elif name in KEYS:
            keys += [(t + i * step, KEYS[name]) for i in range(int(arg or 1))]
    if showing is not None:
        shown.append((showing, end))
    return shown, captions, keys


def video_clock(shown):
    """Maps wall-clock time to time in the video, which plays the shown stretches end to end."""
    def video(w):
        before = 0.0
        for s, e in shown:
            if w < e:
                return before + max(w - s, 0)
            before += e - s
        return before
    return video


def played(mpv_log):
    """What mpv played, as runs of one song at a steady pace: (video id, start,
    end, offset) in wall-clock time, the song being at second w - offset at w."""
    runs, cur, path, paused = [], None, None, False

    def stop(t):
        nonlocal cur
        if cur:
            runs.append((cur[0], cur[1], t, float(np.median(cur[2]))))
            cur = None

    for t, name, data in mpv_log:
        if name == "path":
            stop(t)
            path = data
        elif name == "pause":
            paused = data
            stop(t)
        elif name == "time-pos":
            vid = VIDEO_ID.search(path or "")
            if data is None or paused or not vid or cur and abs(t - data - cur[2][-1]) > 0.25:  # a seek
                stop(t)
            if data is not None and not paused and vid:
                cur = cur or [vid[1], t, []]
                cur[2].append(t - data)
    stop(mpv_log[-1][0] if mpv_log else 0)
    return runs


def backdrop(w, h, box):
    """A w x h gradient with the shadow of the window at box on it, and the mask
    that rounds the window's corners (the tape fills them with the window's own color)."""
    left, top, right, bottom = box
    bg, mask = BUILD / f"bg-{w}x{h}.png", BUILD / f"mask-{w}x{h}.png"
    run("ffmpeg", "-loglevel", "error", "-y", "-f", "lavfi", "-i",
        f"gradients=s={w}x{h}:c0=0x7F5AF0:c1=0xFF6AD5:c2=0x2CB1FF:n=3:x0=0:y0=0:x1={w}:y1={h}:speed=0",
        "-frames:v", "1", bg)
    img = Image.open(bg).convert("RGB")
    shadow = Image.new("L", img.size)
    ImageDraw.Draw(shadow).rounded_rectangle((left, top + 16, right, bottom + 16), 14, fill=110)
    img.paste(CRUST, (0, 0, *img.size), shadow.filter(ImageFilter.GaussianBlur(24)))
    img.save(bg)
    big = Image.new("L", ((right - left) * 4, (bottom - top) * 4))  # drawn 4x and scaled down to smooth the curve
    ImageDraw.Draw(big).rounded_rectangle((0, 0, big.width - 1, big.height - 1), 14 * 4, fill=255)
    big.resize((right - left, bottom - top), Image.LANCZOS).save(mask)
    return bg, mask


@cache
def font(name, size, weight=None):
    f = ImageFont.truetype(f"/System/Library/Fonts/{name}.ttf", round(size))
    if weight:
        f.set_variation_by_name(weight)
    return f


@cache
def caption_image(text, s=1):  # s scales it
    f = font("SFNS", 34 * s, "Semibold")
    w, h = round(f.getlength(text) + 80 * s), round(72 * s)
    img = Image.new("RGBA", (w, h))
    d = ImageDraw.Draw(img)
    d.rounded_rectangle((0, 0, w - 1, h - 1), 18 * s, fill=BASE + (235,), outline=EDGE)
    d.rounded_rectangle((22 * s, 22 * s, 26 * s, h - 23 * s), 2 * s, fill=TEAL)
    d.text((44 * s, h / 2), text, font=f, fill=TEXT, anchor="lm")
    return img


@cache
def keys_image(caps, lit, s=1):
    f = font("SFNSMono", 28 * s)
    labels = [label if n == 1 else f"{label} ×{n}" for label, n in caps]
    widths = [max(round(64 * s), round(f.getlength(label) + 40 * s)) for label in labels]
    gap = round(10 * s)
    img = Image.new("RGBA", (sum(widths) + gap * (len(widths) - 1), round(68 * s)))
    d = ImageDraw.Draw(img)
    x = 0
    for i, (label, w) in enumerate(zip(labels, widths)):
        hot = lit and i == len(labels) - 1
        d.rounded_rectangle((x, 6 * s, x + w - 1, 67 * s), 12 * s, fill=CRUST)  # the key's side
        d.rounded_rectangle((x, 0, x + w - 1, 61 * s), 12 * s, fill=TEAL if hot else SURFACE, outline=EDGE)
        d.text((x + w / 2, 31 * s), label, font=f, fill=CRUST if hot else TEXT, anchor="mm")
        x += w + gap
    return img


def keycast(keys, now):
    """The keys of the current burst, repeats merged as "↓ ×3", and whether the
    last one was just pressed; None once the burst has faded out."""
    past = [k for k in keys if k[0] <= now]
    if not past:
        return None
    burst = [past.pop()]
    while past and burst[-1][0] - past[-1][0] < 1.2:
        burst.append(past.pop())
    idle = now - burst[0][0]
    alpha = min(1, (1.8 - idle) / 0.3)
    if alpha <= 0:
        return None
    caps = []
    for _, label in reversed(burst):
        if caps and caps[-1][0] == label:
            caps[-1][1] += 1
        else:
            caps.append([label, 1])
    return tuple(tuple(c) for c in caps[-4:]), idle < 0.15, alpha


def faded(img, alpha):
    if alpha >= 1:
        return img
    out = img.copy()
    out.putalpha(img.getchannel("A").point(lambda v: round(v * alpha)))
    return out


def caption_at(captions, now, s=1):
    """The caption showing at now, faded in or out, and how far below its place
    it still is: it rises into place."""
    current = [j for j, (t, _) in enumerate(captions) if t <= now]
    if not current:
        return None
    j = current[-1]
    start, text = captions[j]
    end = captions[j + 1][0] if j + 1 < len(captions) else float("inf")
    rise = min(1, (now - start) / 0.3)
    return faded(caption_image(text, s), min(rise, (end - now) / 0.2)), round((1 - rise) ** 2 * 14 * s)


def bands(captions, keys, frames):
    """The strip under the window, frame by frame, as raw RGBA."""
    keys = [k for k in keys if k[1]]
    for i in range(frames):
        now = i / FPS
        band = Image.new("RGBA", (W, BAND))
        if caption := caption_at(captions, now):
            img, below = caption
            band.alpha_composite(img, (LEFT, (BAND - img.height) // 2 + below))
        if cast := keycast(keys, now):
            caps, lit, alpha = cast
            img = faded(keys_image(caps, lit), alpha)
            band.alpha_composite(img, (RIGHT - img.width, (BAND - img.height) // 2))
        yield band.tobytes()


def span(s):
    return np.arange(int(s * SR)) / SR


def lowpass(x, cutoff, taps=129):
    k = np.sinc(2 * cutoff / SR * (np.arange(taps) - taps // 2)) * np.hamming(taps)
    return np.convolve(x, k / k.sum(), mode="same")


def place(buf, at, sound):
    i = int(at * SR)
    sound = sound[..., : max(0, buf.shape[-1] - i)]
    buf[..., i : i + sound.shape[-1]] += sound


def click(rng, heavy):
    t = span(0.05)
    x = rng.normal(size=len(t))
    tick = (x - lowpass(x, 2000)) * np.exp(-t / 0.003)
    thock = np.sin(2 * np.pi * rng.uniform(150, 210) * (0.75 if heavy else 1) * t) * np.exp(-t / 0.02)
    return (0.5 * tick + 0.6 * thock) * rng.uniform(0.75, 1) * (1.3 if heavy else 1)


@cache
def song(vid):
    """A song's audio as stereo samples: the stream mpv played, kept in build/songs."""
    pcm = BUILD / "songs" / f"{vid}.f32"
    if not pcm.exists():
        pcm.parent.mkdir(exist_ok=True)
        dl = subprocess.Popen(["yt-dlp", "-q", "--no-warnings", "-f", "bestaudio/best", "-o", "-",
                               f"https://www.youtube.com/watch?v={vid}"], stdout=subprocess.PIPE)
        run("ffmpeg", "-loglevel", "error", "-y", "-i", "pipe:", "-f", "f32le", "-ac", "2", "-ar", SR, pcm,
            stdin=dl.stdout)
        if dl.wait():
            pcm.unlink(missing_ok=True)
            sys.exit(f"yt-dlp could not download {vid}")
    return np.fromfile(pcm, "<f4").reshape(-1, 2).T


def soundtrack(runs, keys, shown, video, length):
    mix = np.zeros((2, int(length * SR)))
    for vid, start, end, offset in runs:
        pcm = song(vid)
        for s, e in shown:
            a, b = max(start, s), min(end, e)
            src = round((a - offset) * SR)
            if b <= a or src < 0:
                continue
            chunk = pcm[:, src : src + round((b - a) * SR)]
            i = np.arange(chunk.shape[-1])
            ramp = np.minimum(1, np.minimum(i + 1, len(i) - i) / (0.01 * SR))  # 10 ms, so cuts do not click
            place(mix, video(a), 0.8 * chunk * ramp)
    rng = np.random.default_rng(1)
    for at, label in keys:
        place(mix, at, 0.25 * click(rng, label in ("Space", "Enter")))
    i = np.arange(mix.shape[-1])
    mix *= np.minimum(1, np.minimum(i / (0.3 * SR), (len(i) - i) / (2.5 * SR)))
    mix *= min(1, 0.95 / np.abs(mix).max())
    path = BUILD / "sound.wav"
    with wave.open(str(path), "wb") as f:
        f.setnchannels(2)
        f.setsampwidth(2)
        f.setframerate(SR)
        f.writeframes((mix.T * 32767).astype("<i2").tobytes())
    return path


def main():
    BUILD.mkdir(exist_ok=True)
    bg, mask = backdrop(W, H, (LEFT, TOP, RIGHT, BOTTOM))
    raw, timing = BUILD / "raw.mp4", BUILD / "timing.json"
    log = json.loads(timing.read_text()) if "--no-record" in sys.argv else record(TAPE, timing)
    shown, captions, keys = timeline(TAPE, log["vhs"])
    video = video_clock(shown)
    keys = [(video(t), label) for t, label in keys if any(s <= t < e for s, e in shown)]
    captions = [(video(t), text) for t, text in captions]
    length = video(float("inf"))
    # VHS draws frames a bit slower than real time, so its video is a few
    # percent short: stretch it back to real time, where the sound is.
    frames = float(run("ffprobe", "-v", "error", "-show_entries", "format=duration", "-of", "csv=p=0",
                       raw, capture_output=True, text=True).stdout)
    print(f"shown {length:.2f}s, recording {frames:.2f}s")
    runs = played(log["mpv"])
    sound = soundtrack(runs, keys, shown, video, length)

    out = DEMO / "demo.mp4"
    ffmpeg = subprocess.Popen([str(a) for a in [
        "ffmpeg", "-loglevel", "error", "-y",
        "-loop", "1", "-framerate", FPS, "-i", bg,
        "-i", raw,
        "-f", "rawvideo", "-pix_fmt", "rgba", "-s", f"{W}x{BAND}", "-framerate", FPS, "-i", "pipe:",
        "-i", sound,
        "-loop", "1", "-framerate", FPS, "-i", mask,
        "-filter_complex",
        f"[1]setpts=PTS*{length / frames},fps={FPS},crop={RIGHT - LEFT}:{BOTTOM - TOP}:48:48[win];"
        f"[4]format=gray[m];[win][m]alphamerge[w];"
        f"[0][w]overlay={LEFT}:{TOP}:shortest=1[v];"
        f"[v][2]overlay=0:{BOTTOM}:shortest=1,format=yuv420p[out]",
        "-map", "[out]", "-map", "3:a", "-c:v", "libx264", "-crf", "18", "-preset", "slow",
        "-c:a", "aac", "-b:a", "192k", "-movflags", "+faststart", "-shortest", out,
    ]], stdin=subprocess.PIPE)
    for band in bands(captions, keys, round(length * FPS)):
        ffmpeg.stdin.write(band)
    ffmpeg.stdin.close()
    if ffmpeg.wait():
        sys.exit("ffmpeg failed")

    run("ffmpeg", "-loglevel", "error", "-y", "-i", out, "-vf",
        "fps=12,scale=960:-1:flags=lanczos,split[a][b];[a]palettegen=stats_mode=diff[p];"
        "[b][p]paletteuse=dither=bayer:bayer_scale=5:diff_mode=rectangle", DEMO / "demo.gif")
    print(f"wrote {out} and {DEMO / 'demo.gif'}")


if __name__ == "__main__":
    main()
