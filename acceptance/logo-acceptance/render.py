#!/usr/bin/env python3
"""Real-TTY logo acceptance: parse tmux capture-pane -e, verify pixels, render PNG."""
import re, sys, unicodedata
from PIL import Image, ImageDraw, ImageFont

ROOT = "/root/cli-aisuan"
ANSI_FILE = sys.argv[1] if len(sys.argv) > 1 else "/tmp/aisuan-logo-accept/cap-120x40.ansi"
OUT_PNG = sys.argv[2] if len(sys.argv) > 2 else "/tmp/aisuan-logo-accept/cap-120x40.png"
import os
W, H = int(os.environ.get('CAP_W', '120')), int(os.environ.get('CAP_H', '40'))

base16 = [
    (0,0,0),(205,49,49),(13,188,121),(229,229,16),(36,114,200),(188,63,188),(17,168,205),(229,229,229),
    (102,102,102),(241,76,76),(35,209,139),(245,245,67),(59,142,234),(214,112,214),(41,184,219),(255,255,255),
]
def xterm(n):
    if n is None: return None
    if n < 16: return base16[n]
    if n < 232:
        n -= 16
        r, g, b = n // 36, (n % 36) // 6, n % 6
        conv = lambda v: 0 if v == 0 else 55 + 40*v
        return (conv(r), conv(g), conv(b))
    v = 8 + (n - 232) * 10
    return (v, v, v)

def cell_metrics(ch):
    if unicodedata.combining(ch): return 0
    return 2 if unicodedata.east_asian_width(ch) in ("W", "F") else 1

def parse_ansi(text):
    rows = [[{"ch": " ", "w": 1, "fg": None, "bg": None} for _ in range(W)] for _ in range(H)]
    fg = bg = None
    r = c = 0
    i = 0
    n = len(text)
    while i < n:
        ch = text[i]
        if ch == "\x1b":
            m = re.match(r"\x1b\[([0-9;?]*)([A-Za-z])", text[i:])
            if not m:
                i += 1
                continue
            params, final = m.group(1), m.group(2)
            if final == "m":
                ps = [int(x) if x else 0 for x in params.split(";")] if params else [0]
                j = 0
                while j < len(ps):
                    p = ps[j]
                    if p == 0: fg = bg = None
                    elif p == 39: fg = None
                    elif p == 49: bg = None
                    elif p == 38 and j + 2 < len(ps) and ps[j+1] == 5:
                        fg = ps[j+2]; j += 2
                    elif p == 48 and j + 2 < len(ps) and ps[j+1] == 5:
                        bg = ps[j+2]; j += 2
                    elif p == 38 and j + 4 < len(ps) and ps[j+1] == 2:
                        fg = ("rgb", ps[j+2], ps[j+3], ps[j+4]); j += 4
                    elif p == 48 and j + 4 < len(ps) and ps[j+1] == 2:
                        bg = ("rgb", ps[j+2], ps[j+3], ps[j+4]); j += 4
                    j += 1
            elif final == "K":
                for x in range(c, W):
                    rows[r][x] = {"ch": " ", "w": 1, "fg": fg, "bg": bg}
            i += len(m.group(0))
            continue
        if ch == "\r":
            c = 0; i += 1; continue
        if ch == "\n":
            r += 1; c = 0; i += 1; continue
        if r >= H:
            i += 1; continue
        w = cell_metrics(ch)
        if w == 0:
            i += 1; continue
        if c < W:
            rows[r][c] = {"ch": ch, "w": w, "fg": fg, "bg": bg}
            if w == 2 and c + 1 < W:
                rows[r][c+1] = {"ch": "", "w": 0, "fg": fg, "bg": bg}
            c += w
        i += 1
    return rows

def color_rgb(c, default):
    if c is None: return default
    if isinstance(c, tuple): return c[1:]
    return xterm(c)

def render_png(rows, path, scale=1, crop_rows=None):
    cw, ch = 10, 20
    row_idx = list(range(H)) if crop_rows is None else list(range(*crop_rows))
    img = Image.new("RGB", (W*cw, len(row_idx)*ch), (16,16,16))
    d = ImageDraw.Draw(img)
    mono = ImageFont.truetype("/usr/share/fonts/truetype/dejavu/DejaVuSansMono.ttf", 17)
    cjk = ImageFont.truetype("/usr/share/fonts/truetype/wqy/wqy-zenhei.ttc", 18)
    for ri, r in enumerate(row_idx):
        y0 = ri * ch
        for x in range(W):
            cell = rows[r][x]
            if cell["w"] == 0: continue
            x0 = x * cw
            bg = color_rgb(cell["bg"], (16,16,16))
            if bg != (16,16,16):
                d.rectangle([x0, y0, x0 + cell["w"]*cw - 1, y0 + ch - 1], fill=bg)
            ch_ = cell["ch"]
            fg = color_rgb(cell["fg"], (208,208,208))
            if ch_ in ("▀", "▄", "█"):
                if ch_ in ("▀", "█"):
                    d.rectangle([x0, y0, x0+cw-1, y0+ch//2-1], fill=fg)
                if ch_ in ("▄", "█"):
                    d.rectangle([x0, y0+ch//2, x0+cw-1, y0+ch-1], fill=fg)
            elif ch_.strip():
                font = cjk if cell["w"] == 2 else mono
                d.text((x0, y0 - 1), ch_, font=font, fill=fg)
    if scale != 1:
        img = img.resize((img.width*scale, img.height*scale), Image.NEAREST)
    img.save(path)
    return path

src = open(ROOT + "/internal/tui/logo.go", encoding="utf-8").read()
glyphs = {}
for ch, body in re.findall(r"'([A-Z])':\s*\{([^}]*)\}", src)[:6]:
    glyphs[ch] = re.findall(r'"([X.]+)"', body)
word = "AISUAN"
raw_gap = int(re.search(r"logoPixelGap\s*=\s*(\d+)", src).group(1))
off = int(re.search(r"logoShadowOffset\s*=\s*(\d+)", src).group(1))
faceW = sum(len(glyphs[c][0]) for c in word) + raw_gap * (len(word)-1)
faceH = max(len(glyphs[c]) for c in word)
face = [[False]*faceW for _ in range(faceH)]
x0 = 0
for c in word:
    g = glyphs[c]
    for y, row in enumerate(g):
        for x, v in enumerate(row):
            if v == "X": face[y][x0+x] = True
    x0 += len(g[0]) + raw_gap
EW, EH = faceW + off, faceH + off
expected = [[0]*EW for _ in range(EH)]
for dx, dy, color in ((3,3,"137"),(2,2,"180"),(1,1,"22"),(0,0,"114")):
    for y in range(faceH):
        for x in range(faceW):
            if face[y][x]:
                expected[y+dy][x+dx] = str(color)

rows = parse_ansi(open(ANSI_FILE, encoding="utf-8").read())
cap = [[None]*(2*W) for _ in range(2*H)]
for r in range(H):
    for c in range(W):
        cell = rows[r][c]
        ch = cell["ch"]
        fg, bg = cell["fg"], cell["bg"]
        if isinstance(fg, tuple) or isinstance(bg, tuple):
            continue
        if ch == "█":
            cap[2*r][c] = fg; cap[2*r+1][c] = fg
        elif ch == "▀":
            cap[2*r][c] = fg; cap[2*r+1][c] = bg
        elif ch == "▄":
            cap[2*r][c] = bg; cap[2*r+1][c] = fg
        elif ch == " ":
            if bg is not None:
                cap[2*r][c] = bg; cap[2*r+1][c] = bg
errs = []
for y in range(EH):
    for x in range(EW):
        got = None if cap[y][x] is None else str(cap[y][x])
        want = None if expected[y][x] == 0 else expected[y][x]
        if want != got:
            errs.append((y, x, want, got))
print(f"expected grid: {EW}x{EH} px -> {(EH+1)//2} rows x {EW} cols; glyphs={list(glyphs)}; face={faceW}x{faceH}")
if os.environ.get('RENDER_ONLY') != '1':
    print(f"logo pixel mismatches: {len(errs)}")
    if errs:
        print("first 20 mismatches:", errs[:20])
        sys.exit(1)
from collections import Counter
print("logo color census (px):", dict(Counter(None if c is None else str(c) for row in cap[:EH] for c in row[:EW])))
print("logo rows plain preview:")
for r in range((EH+1)//2):
    print("  " + "".join(rows[r][c]["ch"] for c in range(EW)).rstrip())
render_png(rows, OUT_PNG)
render_png(rows, OUT_PNG.replace(".png", "-logo.png"), scale=3, crop_rows=(0, min(8, H)))
print("wrote", OUT_PNG, "and", OUT_PNG.replace(".png", "-logo.png"))
