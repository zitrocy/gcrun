#!/usr/bin/env python3
"""Turn the .ans files from TestRenderDocShots into README screenshots.

    GCRUN_SHOTS=/tmp/shots go test ./internal/ui -run TestRenderDocShots
    python3 scripts/render-shots.py /tmp/shots assets/shots

Renders each ANSI capture as a terminal window PNG, then stitches the main
screens into a looping GIF. Requires Pillow.
"""
import os
import re
import sys
import unicodedata

from PIL import Image, ImageDraw, ImageFont

MONO = "/usr/share/fonts/truetype/dejavu/DejaVuSansMono.ttf"
MONO_B = "/usr/share/fonts/truetype/dejavu/DejaVuSansMono-Bold.ttf"
CJK = "/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc"
CJK_B = "/usr/share/fonts/opentype/noto/NotoSansCJK-Bold.ttc"
CJK_INDEX = 2  # Noto Sans Mono CJK KR

FG = (214, 222, 235)
BG = (13, 20, 32)
SIZE = 19

BASE16 = [
    (0x15, 0x1B, 0x26), (0xE0, 0x6C, 0x75), (0x3D, 0xDC, 0x97), (0xF2, 0xA3, 0x3C),
    (0x61, 0xAF, 0xEF), (0xC6, 0x8A, 0xFF), (0x56, 0xB6, 0xC2), (0xAB, 0xB2, 0xBF),
    (0x5C, 0x63, 0x70), (0xFF, 0x8A, 0x93), (0x6E, 0xE7, 0xB0), (0xFF, 0xC2, 0x66),
    (0x82, 0xC2, 0xFF), (0xD9, 0xAA, 0xFF), (0x7F, 0xD4, 0xDE), (0xF2, 0xF6, 0xFC),
]

SGR_RE = re.compile(r"\x1b\[([0-9;:]*)m")
ANSI_OTHER = re.compile(r"\x1b\[[0-9;?]*[A-Za-z]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b[()][B0]")


def xterm256(n):
    if n < 16:
        return BASE16[n]
    if n < 232:
        n -= 16
        lv = [0, 95, 135, 175, 215, 255]
        return (lv[n // 36], lv[(n // 6) % 6], lv[n % 6])
    v = 8 + (n - 232) * 10
    return (v, v, v)


class Cell:
    __slots__ = ("ch", "fg", "bg", "bold", "wide")

    def __init__(self, ch, fg, bg, bold, wide):
        self.ch, self.fg, self.bg, self.bold, self.wide = ch, fg, bg, bold, wide


def parse(text):
    """ANSI text -> grid of Cell rows."""
    rows, cur = [], []
    fg, bg, bold, faint, rev = FG, None, False, False, False

    def push(ch, w):
        f, b = (fg, bg)
        if faint:
            f = tuple(int(c * 0.6) for c in f)
        if rev:
            f, b = (b or BG), f
        cur.append(Cell(ch, f, b, bold, w == 2))

    for raw_line in text.split("\n"):
        cur = []
        i = 0
        line = ANSI_OTHER.sub("", raw_line) if "\x1b" in raw_line and not SGR_RE.search(raw_line) else raw_line
        while i < len(line):
            m = SGR_RE.match(line, i)
            if m:
                codes = [int(c) for c in re.split("[;:]", m.group(1)) if c.isdigit()] or [0]
                j = 0
                while j < len(codes):
                    c = codes[j]
                    if c == 0:
                        fg, bg, bold, faint, rev = FG, None, False, False, False
                    elif c == 1:
                        bold = True
                    elif c == 2:
                        faint = True
                    elif c == 7:
                        rev = True
                    elif c == 22:
                        bold = faint = False
                    elif c == 27:
                        rev = False
                    elif 30 <= c <= 37:
                        fg = BASE16[c - 30]
                    elif 90 <= c <= 97:
                        fg = BASE16[c - 90 + 8]
                    elif 40 <= c <= 47:
                        bg = BASE16[c - 40]
                    elif 100 <= c <= 107:
                        bg = BASE16[c - 100 + 8]
                    elif c == 39:
                        fg = FG
                    elif c == 49:
                        bg = None
                    elif c in (38, 48) and j + 1 < len(codes):
                        mode = codes[j + 1]
                        if mode == 2 and j + 4 < len(codes):
                            col = (codes[j + 2], codes[j + 3], codes[j + 4]); j += 4
                        elif mode == 5 and j + 2 < len(codes):
                            col = xterm256(codes[j + 2]); j += 2
                        else:
                            j += 1; col = None
                        if col is not None:
                            if c == 38:
                                fg = col
                            else:
                                bg = col
                    j += 1
                i = m.end()
                continue
            ch = line[i]
            if ch == "\x1b":
                i += 1
                continue
            if ch == "\r":
                i += 1
                continue
            w = 2 if unicodedata.east_asian_width(ch) in ("W", "F") else 1
            push(ch, w)
            if w == 2:
                cur.append(None)  # continuation slot
            i += 1
        rows.append(cur)
    while rows and not any(c and c.ch.strip() for c in rows[-1]):
        rows.pop()
    return rows


def render(rows, title):
    mono = ImageFont.truetype(MONO, SIZE)
    mono_b = ImageFont.truetype(MONO_B, SIZE)
    cw = round(mono.getlength("M"))
    ch_ = round(SIZE * 1.34)
    cjk = ImageFont.truetype(CJK, 2 * cw, index=CJK_INDEX)
    cjk_b = ImageFont.truetype(CJK_B, 2 * cw, index=CJK_INDEX)

    cols = max((len(r) for r in rows), default=0)
    pad, bar = 18, 38
    tw, th = cols * cw + pad * 2, len(rows) * ch_ + pad * 2
    W, H = tw, th + bar
    shadow = 26
    canvas = Image.new("RGBA", (W + shadow * 2, H + shadow * 2), (0, 0, 0, 0))

    sh = Image.new("RGBA", canvas.size, (0, 0, 0, 0))
    ImageDraw.Draw(sh).rounded_rectangle(
        [shadow, shadow + 8, shadow + W, shadow + H + 8], radius=12, fill=(0, 0, 0, 90))
    from PIL import ImageFilter
    canvas.alpha_composite(sh.filter(ImageFilter.GaussianBlur(11)))

    win = Image.new("RGBA", (W, H), (0, 0, 0, 0))
    d = ImageDraw.Draw(win)
    d.rounded_rectangle([0, 0, W - 1, H - 1], radius=12, fill=BG + (255,))
    d.rounded_rectangle([0, 0, W - 1, bar + 12], radius=12, fill=(24, 33, 50, 255))
    d.rectangle([0, bar, W - 1, bar + 1], fill=(40, 54, 80, 255))
    for k, col in enumerate([(255, 95, 86), (255, 189, 46), (39, 201, 63)]):
        d.ellipse([16 + k * 20, bar // 2 - 6, 28 + k * 20, bar // 2 + 6], fill=col + (255,))
    tf = ImageFont.truetype(MONO, 15)
    d.text((W // 2 - d.textlength(title, font=tf) / 2, bar // 2 - 9), title,
           font=tf, fill=(136, 158, 194, 255))

    for y, row in enumerate(rows):
        py = bar + pad + y * ch_
        for x, cell in enumerate(row):
            if cell is None:
                continue
            px = pad + x * cw
            if cell.bg:
                w = cw * (2 if cell.wide else 1)
                d.rectangle([px, py, px + w - 1, py + ch_ - 1], fill=cell.bg + (255,))
            if cell.ch == " ":
                continue
            f = (cjk_b if cell.bold else cjk) if cell.wide else (mono_b if cell.bold else mono)
            d.text((px, py + (1 if cell.wide else 2)), cell.ch, font=f, fill=cell.fg + (255,))

    canvas.alpha_composite(win, (shadow, shadow))
    return canvas


def main():
    src = sys.argv[1] if len(sys.argv) > 1 else "/tmp/shots"
    dst = sys.argv[2] if len(sys.argv) > 2 else "assets/shots"
    os.makedirs(dst, exist_ok=True)
    titles = {
        "01-services": "gcrun — services",
        "02-detail": "gcrun — service detail",
        "03-logs": "gcrun — logs",
        "04-revisions": "gcrun — revisions & traffic",
        "05-rollback": "gcrun — rollback",
        "06-monitoring": "gcrun — monitoring",
        "07-help": "gcrun — help (?)",
    }
    made = []
    for name in sorted(os.listdir(src)):
        if not name.endswith(".ans"):
            continue
        stem = name[:-4]
        with open(os.path.join(src, name), encoding="utf-8") as fh:
            img = render(parse(fh.read()), titles.get(stem, "gcrun"))
        out = os.path.join(dst, stem + ".png")
        img.save(out)
        made.append((stem, out, img))
        print("wrote", out, img.size)

    order = ["01-services", "02-detail", "03-logs", "04-revisions", "05-rollback"]
    frames = [img for stem, _, img in sorted(made) if stem in order]
    if frames:
        w = max(f.width for f in frames); h = max(f.height for f in frames)
        canvases = []
        for f in frames:
            c = Image.new("RGBA", (w, h), (0, 0, 0, 0))
            c.alpha_composite(f, ((w - f.width) // 2, 0))
            canvases.append(c.convert("P", palette=Image.ADAPTIVE, colors=255))
        gif = os.path.join(dst, "gcrun-tour.gif")
        canvases[0].save(gif, save_all=True, append_images=canvases[1:],
                         duration=1900, loop=0, optimize=True, disposal=2)
        print("wrote", gif)


if __name__ == "__main__":
    main()
