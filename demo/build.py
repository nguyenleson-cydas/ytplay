# /// script
# requires-python = ">=3.11"
# dependencies = ["numpy", "pillow"]
# ///
"""Build demo/demo.mp4 and demo/demo.gif from demo/demo.tape.

Records the tape with VHS, puts the terminal on a 1080p background with the
tape's captions ("#>" lines) and a keycast under it, and adds a soundtrack:
an original lo-fi loop (nothing to get a copyright claim on) and a key click
for every keystroke.

Run from the repo root:  uv run demo/build.py [--no-record]
(add --native-tls to uv if your network re-signs TLS).
--no-record reuses the last recording, to try new captions or sound quickly.
"""

import re
import subprocess
import sys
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

CAPTION_FONT = ImageFont.truetype("/System/Library/Fonts/SFNS.ttf", 34)
CAPTION_FONT.set_variation_by_name("Semibold")
KEY_FONT = ImageFont.truetype("/System/Library/Fonts/SFNSMono.ttf", 28)

KEYS = {"Enter": "Enter", "Space": "Space", "Escape": "Esc", "Tab": "Tab", "Backspace": "⌫",
        "Up": "↑", "Down": "↓", "Left": "←", "Right": "→"}


def run(*args, **kw):
    return subprocess.run([str(a) for a in args], check=True, **kw)


def seconds(s):
    n, unit = re.fullmatch(r"([\d.]+)(ms|s)?", s).groups()
    return float(n) / (1000 if unit == "ms" else 1)


def timeline():
    """Replay the tape's timing: captions, keystrokes and how long the video is.
    A keystroke is (time, keycap label), with no label for words typed into the
    app or shell: they are on screen already."""
    t, shown, speed = 0.0, True, 0.05
    captions, keys = [], []
    for line in TAPE.read_text().splitlines():
        line = line.strip()
        if line.startswith("#>"):
            captions.append((t, line[2:].strip()))
            continue
        if not line or line.startswith("#"):
            continue
        cmd, _, arg = line.partition(" ")
        name, _, at = cmd.partition("@")
        step = seconds(at) if at else speed
        if name == "Set" and arg.startswith("TypingSpeed"):
            speed = seconds(arg.split()[1])
        elif name in ("Hide", "Show"):
            shown = name == "Show"
        elif not shown:
            continue
        elif name.startswith("Wait"):
            sys.exit(f"{TAPE}: a Wait must be hidden, or the timing is unknown: {line}")
        elif name == "Sleep":
            t += seconds(arg)
        elif name == "Type":
            text = arg.strip('"')
            for ch in text:
                keys.append((t, ch if len(text) <= 2 else None))
                t += step
        elif name in KEYS:
            for _ in range(int(arg or 1)):
                keys.append((t, KEYS[name]))
                t += step
    return captions, keys, t


def backdrop():
    """The gradient with the window's shadow on it, and the mask that rounds the
    window's corners (the tape fills them with the window's own color)."""
    bg, mask = BUILD / "bg.png", BUILD / "mask.png"
    run("ffmpeg", "-loglevel", "error", "-y", "-f", "lavfi", "-i",
        f"gradients=s={W}x{H}:c0=0x7F5AF0:c1=0xFF6AD5:c2=0x2CB1FF:n=3:x0=0:y0=0:x1={W}:y1={H}:speed=0",
        "-frames:v", "1", bg)
    img = Image.open(bg).convert("RGB")
    shadow = Image.new("L", img.size)
    ImageDraw.Draw(shadow).rounded_rectangle((LEFT, TOP + 16, RIGHT, BOTTOM + 16), 14, fill=110)
    img.paste(CRUST, (0, 0, *img.size), shadow.filter(ImageFilter.GaussianBlur(24)))
    img.save(bg)
    big = Image.new("L", ((RIGHT - LEFT) * 4, (BOTTOM - TOP) * 4))  # drawn 4x and scaled down to smooth the curve
    ImageDraw.Draw(big).rounded_rectangle((0, 0, big.width - 1, big.height - 1), 14 * 4, fill=255)
    big.resize((RIGHT - LEFT, BOTTOM - TOP), Image.LANCZOS).save(mask)
    return bg, mask


@cache
def caption_image(text):
    w = round(CAPTION_FONT.getlength(text)) + 80
    img = Image.new("RGBA", (w, 72))
    d = ImageDraw.Draw(img)
    d.rounded_rectangle((0, 0, w - 1, 71), 18, fill=BASE + (235,), outline=EDGE)
    d.rounded_rectangle((22, 22, 26, 49), 2, fill=TEAL)
    d.text((44, 36), text, font=CAPTION_FONT, fill=TEXT, anchor="lm")
    return img


@cache
def keys_image(caps, lit):
    labels = [label if n == 1 else f"{label} ×{n}" for label, n in caps]
    widths = [max(64, round(KEY_FONT.getlength(label)) + 40) for label in labels]
    img = Image.new("RGBA", (sum(widths) + 10 * (len(widths) - 1), 68))
    d = ImageDraw.Draw(img)
    x = 0
    for i, (label, w) in enumerate(zip(labels, widths)):
        hot = lit and i == len(labels) - 1
        d.rounded_rectangle((x, 6, x + w - 1, 67), 12, fill=CRUST)  # the key's side
        d.rounded_rectangle((x, 0, x + w - 1, 61), 12, fill=TEAL if hot else SURFACE, outline=EDGE)
        d.text((x + w / 2, 31), label, font=KEY_FONT, fill=CRUST if hot else TEXT, anchor="mm")
        x += w + 10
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


def bands(captions, keys, frames):
    """The strip under the window, frame by frame, as raw RGBA."""
    keys = [k for k in keys if k[1]]
    for i in range(frames):
        now = i / FPS
        band = Image.new("RGBA", (W, BAND))
        current = [j for j, (t, _) in enumerate(captions) if t <= now]
        if current:
            j = current[-1]
            start, text = captions[j]
            end = captions[j + 1][0] if j + 1 < len(captions) else float("inf")
            rise = min(1, (now - start) / 0.3)
            img = caption_image(text)
            y = (BAND - img.height) // 2 + round((1 - rise) ** 2 * 14)
            band.alpha_composite(faded(img, min(rise, (end - now) / 0.2)), (LEFT, y))
        if cast := keycast(keys, now):
            caps, lit, alpha = cast
            img = keys_image(caps, lit)
            band.alpha_composite(faded(img, alpha), (RIGHT - img.width, (BAND - img.height) // 2))
        yield band.tobytes()


# Sound: a lo-fi loop at 80 bpm over Dm9 G13 Cmaj9 Am9, with a melody every
# other four bars, a soft swung beat, vinyl crackle and some room.

BPM, SWING = 80, 0.62
CHORDS = [(38, [53, 57, 60, 64]), (43, [53, 59, 64, 69]), (36, [52, 55, 59, 62]), (45, [55, 60, 64, 71])]
MELODY = [  # (beat, MIDI note, beats) for each chord's bar
    [(0.62, 76, 0.6), (1, 74, 1), (2.62, 72, 1.2)],
    [(0.62, 74, 1.4), (2.62, 71, 1.2)],
    [(0, 76, 1.4), (2, 74, 0.6), (2.62, 72, 1.2)],
    [(0.62, 69, 2.8)],
]


def hz(m):
    return 440 * 2 ** ((m - 69) / 12)


def span(s):
    return np.arange(int(s * SR)) / SR


def envelope(t, attack, decay, hold=None, release=0.1):
    e = (1 - np.exp(-t / attack)) * np.exp(-t / decay)
    return e if hold is None else e * np.exp(-np.maximum(t - hold, 0) / release)


def lowpass(x, cutoff, taps=129):
    k = np.sinc(2 * cutoff / SR * (np.arange(taps) - taps // 2)) * np.hamming(taps)
    return np.convolve(x, k / k.sum(), mode="same")


def convolve(x, ir):
    n = 1 << (len(x) + len(ir)).bit_length()
    return np.fft.irfft(np.fft.rfft(x, n) * np.fft.rfft(ir, n), n)[: len(x)]


def place(buf, at, sound):
    i = int(at * SR)
    sound = sound[: max(0, buf.shape[-1] - i)]
    buf[..., i : i + len(sound)] += sound


def piano(m, beats):  # FM electric piano, two voices a hair apart
    t, f = span(beats * 60 / BPM + 0.6), hz(m)
    index = 1.6 * np.exp(-t / 0.3) + 0.2
    tone = sum(np.sin(2 * np.pi * f * d * t + index * np.sin(2 * np.pi * f * d * t)) for d in (1, 1.004))
    return tone / 2 * envelope(t, 0.004, 1.2, beats * 60 / BPM, 0.15) * (1 + 0.15 * np.sin(2 * np.pi * 4.5 * t))


def bass(m, beats):
    t, f = span(beats * 60 / BPM + 0.3), hz(m)
    return (np.sin(2 * np.pi * f * t) + 0.25 * np.sin(4 * np.pi * f * t)) * envelope(t, 0.01, 0.9, beats * 60 / BPM, 0.06)


def lead(m, beats):
    t = span(beats * 60 / BPM + 0.8)
    vibrato = 1 + 0.003 * np.sin(2 * np.pi * 5 * t) * np.minimum(t / 0.4, 1)
    p = 2 * np.pi * hz(m) * np.cumsum(vibrato) / SR
    return (np.sin(p) + 0.2 * np.sin(2 * p) + 0.08 * np.sin(3 * p)) * envelope(t, 0.02, 1.0, beats * 60 / BPM, 0.25)


def kick():
    t = span(0.45)
    return np.sin(2 * np.pi * np.cumsum(48 + 70 * np.exp(-t / 0.04)) / SR) * np.exp(-t / 0.16)


def snare(rng):
    t = span(0.3)
    x = rng.normal(size=len(t))
    return 0.5 * (lowpass(x, 5000) - lowpass(x, 900)) * np.exp(-t / 0.09) + 0.4 * np.sin(2 * np.pi * 185 * t) * np.exp(-t / 0.04)


def hat(rng):
    t = span(0.08)
    x = rng.normal(size=len(t))
    return (x - lowpass(x, 7000)) * np.exp(-t / 0.018)


def click(rng, heavy):
    t = span(0.05)
    x = rng.normal(size=len(t))
    tick = (x - lowpass(x, 2000)) * np.exp(-t / 0.003)
    thock = np.sin(2 * np.pi * rng.uniform(150, 210) * (0.75 if heavy else 1) * t) * np.exp(-t / 0.02)
    return (0.5 * tick + 0.6 * thock) * rng.uniform(0.75, 1) * (1.3 if heavy else 1)


def music(n, rng):
    beat = 60 / BPM
    song, drums = np.zeros(n), np.zeros(n)
    for b in range(int(n / SR / (4 * beat)) + 1):
        t0 = b * 4 * beat
        root, chord = CHORDS[b % 4]
        for i, m in enumerate(chord):  # strummed, then hit again on the swung "and" of 3
            place(song, t0 + 0.012 * i, 0.11 * piano(m, 2.4))
            place(song, t0 + (2 + SWING) * beat + 0.01 * i, 0.07 * piano(m, 1.2))
        place(song, t0, 0.35 * bass(root, 1.8))
        place(song, t0 + (2 + SWING) * beat, 0.28 * bass(root, 1.2))
        if b >= 1:  # the beat comes in on the second bar
            place(drums, t0, 0.7 * kick())
            place(drums, t0 + (2 + SWING) * beat, 0.55 * kick())
            for s in (1, 3):
                place(drums, t0 + s * beat, 0.35 * snare(rng))
            for e in range(8):
                place(drums, t0 + (e // 2 + SWING * (e % 2)) * beat, (0.10 if e % 2 else 0.14) * hat(rng))
        if b % 8 >= 4:
            for at, m, beats in MELODY[b % 4]:
                place(song, t0 + at * beat, 0.16 * lead(m, beats))
    song = lowpass(song, 4500) + drums  # muffled keys, crisp hats
    song += lowpass((rng.random(n) < 3 / SR) * rng.uniform(-0.5, 0.5, n), 2500)
    song += 0.004 * lowpass(rng.normal(size=n), 3000)
    t = span(1.8)
    room = [convolve(song, lowpass(rng.normal(size=len(t)), 3500) * np.exp(-t / 0.4)) for _ in range(2)]
    return np.stack([song + 0.3 * r * np.abs(song).max() / np.abs(r).max() for r in room])


def soundtrack(keys, length):
    rng = np.random.default_rng(1)
    n = int(length * SR)
    song = music(n, rng)
    clicks = np.zeros(n)
    for at, label in keys:
        place(clicks, at, click(rng, label in ("Space", "Enter")))
    mix = 0.55 * song / np.abs(song).max() + 0.5 * clicks / np.abs(clicks).max()
    i = np.arange(n)
    mix *= np.minimum(1, np.minimum(i / (0.5 * SR), (n - i) / (2.5 * SR)))
    mix *= 0.9 / np.abs(mix).max()
    path = BUILD / "sound.wav"
    with wave.open(str(path), "wb") as f:
        f.setnchannels(2)
        f.setsampwidth(2)
        f.setframerate(SR)
        f.writeframes((mix.T * 32767).astype("<i2").tobytes())
    return path


def main():
    BUILD.mkdir(exist_ok=True)
    bg, mask = backdrop()
    raw = BUILD / "raw.mp4"
    if "--no-record" not in sys.argv:
        run("vhs", "-q", TAPE, cwd=DEMO.parent)  # the tape's paths start at the repo root
    length = float(run("ffprobe", "-v", "error", "-show_entries", "format=duration", "-of", "csv=p=0",
                       raw, capture_output=True, text=True).stdout)
    captions, keys, shown = timeline()
    # VHS draws frames a bit slower than real time, so the recording runs a few
    # percent shorter than the tape, evenly: stretch the tape's times to fit.
    scale = length / shown
    captions = [(t * scale, text) for t, text in captions]
    keys = [(t * scale, label) for t, label in keys]
    print(f"tape {shown:.2f}s, recording {length:.2f}s")
    sound = soundtrack(keys, length)

    out = DEMO / "demo.mp4"
    ffmpeg = subprocess.Popen([str(a) for a in [
        "ffmpeg", "-loglevel", "error", "-y",
        "-loop", "1", "-framerate", FPS, "-i", bg,
        "-i", raw,
        "-f", "rawvideo", "-pix_fmt", "rgba", "-s", f"{W}x{BAND}", "-framerate", FPS, "-i", "pipe:",
        "-i", sound,
        "-loop", "1", "-framerate", FPS, "-i", mask,
        "-filter_complex",
        f"[1]crop={RIGHT - LEFT}:{BOTTOM - TOP}:48:48[win];[4]format=gray[m];[win][m]alphamerge[w];"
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
