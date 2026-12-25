#!/usr/bin/env python3
"""Render AISUAN green/khaki logo concept board (256-color terminal palette)."""
import re
from PIL import Image, ImageDraw, ImageFont

ROOT = "/root/cli-aisuan"
OUT = "/root/cli-aisuan/acceptance/logo-proposals/green-concepts.png"

HEX = {
    22: "#005F00", 35: "#00AF5F", 42: "#00D787", 78: "#5FD787",
    114: "#87D787", 121: "#87FFAF", 137: "#AF875F", 180: "#D7AF87",
    196: "#FF0000", 241: "#626262", 244: "#808080", 252: "#D0D0D0",
}

def rgb(code):
    h = HEX[code].lstrip("#")
    return tuple(int(h[i:i + 2], 16) for i in (0, 2, 4))

WQY = "/usr/share/fonts/truetype/wqy/wqy-zenhei.ttc"
MONO = "/usr/share/fonts/truetype/dejavu/DejaVuSansMono-Bold.ttf"

def font(sz, mono=False):
    return ImageFont.truetype(MONO if mono else WQY, sz)

# ---------- parse real glyphs from logo.go ----------
src = open(f"{ROOT}/internal/tui/logo.go", encoding="utf-8").read()
glyphs = {}
for ch, body in re.findall(r"'([A-Z])':\s*\{([^}]*)\}", src)[:6]:
    glyphs[ch] = re.findall(r'"([X.]+)"', body)
WORD = "AISUAN"
GAP = 2
faceW = sum(len(glyphs[c][0]) for c in WORD) + GAP * (len(WORD) - 1)
faceH = max(len(glyphs[c]) for c in WORD)
face = [[False] * faceW for _ in range(faceH)]
x0 = 0
for ch in WORD:
    g = glyphs[ch]
    for y, row in enumerate(g):
        for x, v in enumerate(row):
            if v == "X":
                face[y][x0 + x] = True
    x0 += len(g[0]) + GAP

def blank(w, h):
    return [[None] * w for _ in range(h)]

def put(g, x, y, c):
    if 0 <= y < len(g) and 0 <= x < len(g[0]):
        g[y][x] = c

def layered_grid(layers):
    w = faceW + max(dx for dx, dy, c in layers)
    h = faceH + max(dy for dx, dy, c in layers)
    g = blank(w, h)
    for dx, dy, c in layers:
        for y in range(faceH):
            for x in range(faceW):
                if face[y][x]:
                    put(g, x + dx, y + dy, c)
    return g

# 01 current: light face + dark seam + khaki mid/outer hard shadows
g1 = layered_grid([(3, 3, 137), (2, 2, 180), (1, 1, 22), (0, 0, 114)])

# 02 moss gradient face + short khaki shadow
g2 = blank(faceW + 2, faceH + 2)
for dx, dy, c in ((2, 2, 180), (1, 1, 22)):
    for y in range(faceH):
        for x in range(faceW):
            if face[y][x]:
                put(g2, x + dx, y + dy, c)
for y in range(faceH):
    c = 121 if y <= 2 else (114 if y <= 6 else 78)
    for x in range(faceW):
        if face[y][x]:
            put(g2, x, y, c)

# 03 deep primary-green face with light top-edge highlight + 3-step hard shadow
g3 = blank(faceW + 3, faceH + 3)
for dx, dy, c in ((3, 3, 137), (2, 2, 180), (1, 1, 22)):
    for y in range(faceH):
        for x in range(faceW):
            if face[y][x]:
                put(g3, x + dx, y + dy, c)
for y in range(faceH):
    for x in range(faceW):
        if face[y][x]:
            top = y == 0 or not face[y - 1][x]
            put(g3, x, y, 114 if top else 35)

# 04 terminal badge + light wordmark with single khaki shadow
badge = [[None] * 18 for _ in range(18)]
for y in range(18):
    for x in range(18):
        corner = (x in (1, 16) and y in (1, 16))
        if corner:
            continue
        if 1 <= x <= 16 and 1 <= y <= 16:
            edge = x in (1, 16) or y in (1, 16)
            badge[y][x] = 114 if edge else 22
for y, row in enumerate(glyphs["A"]):
    for x, v in enumerate(row):
        if v == "X":
            badge[3 + y][5 + x] = 114
for y in (14, 15):
    for x in range(4, 14):
        badge[y][x] = 180

word4 = blank(faceW + 2, faceH + 2)
for dx, dy, c in ((2, 2, 180), (1, 1, 22), (0, 0, 114)):
    for y in range(faceH):
        for x in range(faceW):
            if face[y][x]:
                put(word4, x + dx, y + dy, c)
g4 = blank(18 + 4 + len(word4[0]), 18)
for y in range(18):
    for x in range(18):
        if badge[y][x] is not None:
            g4[y][x] = badge[y][x]
for y in range(len(word4)):
    for x in range(len(word4[0])):
        if word4[y][x] is not None:
            g4[y + 1][18 + 4 + x] = word4[y][x]

# ---------- drawing helpers ----------
W, H = 1720, 1420
BG = (10, 13, 11)
CARD = (17, 23, 19)
CARD_LINE = (37, 53, 44)
TEXT = (232, 242, 235)
MUTED = (146, 164, 153)
FAINT = (101, 118, 108)
PAPER = (245, 250, 246)

img = Image.new("RGB", (W, H), BG)
d = ImageDraw.Draw(img)

def text(x, y, s, sz, fill, mono=False, bold=0):
    f = font(sz, mono)
    d.text((x, y), s, font=f, fill=fill, stroke_width=bold, stroke_fill=fill)

def text_w(s, sz, mono=False):
    return d.textlength(s, font=font(sz, mono))

def draw_grid(g, cx, y, s):
    gw, gh = len(g[0]) * s, len(g) * s
    xx = cx - gw // 2
    for yy, row in enumerate(g):
        for x, c in enumerate(row):
            if c is None:
                continue
            d.rectangle([xx + x * s, y + yy * s, xx + (x + 1) * s - 1, y + (yy + 1) * s - 1], fill=rgb(c))

def wrapped(lines, x, y, maxw, sz, fill, lh=30):
    f = font(sz)
    for i, ln in enumerate(lines):
        d.text((x, y + i * lh), ln, font=f, fill=fill)

def chip_row(chips, x, y):
    for code, label in chips:
        col = rgb(code)
        d.rectangle([x, y + 3, x + 18, y + 21], fill=col)
        d.rectangle([x, y + 3, x + 18, y + 21], outline=(255, 255, 255, 255), width=1)
        f = font(16)
        s = f"{code} {label}"
        d.text((x + 26, y), s, font=f, fill=(186, 202, 191))
        x += 26 + int(d.textlength(s, font=f)) + 26

def tui_strip(cx, y, x, w):
    d.rounded_rectangle([x, y, x + w, y + 180], radius=12, fill=(9, 12, 10), outline=(31, 45, 37), width=1)
    text(x + 18, y + 12, "TUI 基调搭配", 15, rgb(241))
    # title line
    rx = x + 18
    f21 = font(21)
    for s, c in (("AISUAN ", rgb(35)), ("交付工具链 · TUI 六分区", rgb(35))):
        d.text((rx, y + 38), s, font=f21, fill=c)
        rx += int(d.textlength(s, font=f21))
    # section + badges
    rx = x + 18
    f20 = font(20)
    s = "交付流程分区"
    d.text((rx, y + 76), s, font=f20, fill=rgb(114), stroke_width=1, stroke_fill=rgb(114))
    rx += int(d.textlength(s, font=f20)) + 18
    for s, c, bw in (("[待开始]", rgb(244), 0), ("[进行中]", rgb(180), 1), ("[已完成]", rgb(42), 1), ("[已跳过]", rgb(180), 0)):
        d.text((rx, y + 76), s, font=f20, fill=c, stroke_width=bw, stroke_fill=c)
        rx += int(d.textlength(s, font=f20)) + 10
    # hint line
    rx = x + 18
    f19 = font(19)
    for s, c in (("提示：下一分区 ", rgb(180)), ("Z2 环境预检", rgb(180)), ("   ·   错误色保留 196", rgb(196))):
        d.text((rx, y + 112), s, font=f19, fill=c)
        rx += int(d.textlength(s, font=f19))
    # bottom thin note
    text(x + 18, y + 148, "256 色实机渲染效果，不依赖 truecolor", 14, faint_color)

def card(x, y, num, name, tag, grid, scale, desc_lines, chips, logo_dy=70):
    cw, ch = 800, 560
    d.rounded_rectangle([x, y, x + cw, y + ch], radius=18, fill=CARD, outline=CARD_LINE, width=2)
    text(x + 28, y + 22, num, 18, rgb(180), mono=True)
    text(x + 58, y + 14, name, 30, rgb(114), bold=1)
    tw = text_w(tag, 16)
    tw_box = tw + 28
    d.rounded_rectangle([x + cw - 28 - tw_box, y + 20, x + cw - 28, y + 50], radius=15, fill=(24, 36, 29), outline=(43, 64, 51), width=1)
    text(x + cw - 28 - tw_box + 14, y + 25, tag, 16, rgb(180))
    draw_grid(grid, x + cw // 2, y + logo_dy + (126 - len(grid) * scale) // 2, scale)
    wrapped(desc_lines, x + 28, y + 212, cw - 56, 20, (200, 214, 205), lh=29)
    chip_row(chips, x + 28, y + 292)
    tui_strip(x + cw // 2, y + 352, x + 28, cw - 56)

faint_color = rgb(241)

# ---------- header ----------
d.rectangle([44, 40, 49, 56], fill=rgb(35))
text(60, 38, "AISUAN · 绿色基调 LOGO 方案探索", 18, rgb(180), bold=0)
tx = 44
for s, c in (("【aisuan】", rgb(114)), ("绿色 Logo 方案图", (235, 244, 238))):
    d.text((tx, 66), s, font=font(42), fill=c, stroke_width=1, stroke_fill=c)
    tx += int(d.textlength(s, font=font(42)))
text(44, 124, "xterm-256 终端适配 · 与现版 TUI 的“绿色为主、暖卡其辅助”同源 · 以下为方案示意，尚未写入代码", 19, MUTED)
d.line([44, 162, W - 44, 162], fill=(36, 52, 43), width=1)

# ---------- 2x2 cards ----------
card(44, 184, "01", "翠影硬投", "现版延续", g1, 9,
     ["浅绿字面 114 + 深绿暗缝 22 + 暖卡其 180 / 深卡其 137 三段硬投影。",
      "稳妥、识别延续性最好，现有实机验收即此方案。"],
     [(114, "字面"), (22, "暗缝"), (180, "中影"), (137, "外影")])

card(876, 184, "02", "苔绿渐变", "更轻盈", g2, 9,
     ["字面自上而下 121 → 114 → 78 三段苔绿，投影收短为单层暖卡其 180，",
      "保留深绿暗缝 22；整体更轻快，适合更年轻、偏工具感的界面。"],
     [(121, "上段"), (114, "中段"), (78, "下段"), (22, "暗缝"), (180, "投影")])

card(44, 772, "03", "墨绿浮雕", "更沉稳", g3, 9,
     ["主绿 35 深字面 + 浅绿 114 顶沿高光，暖卡其 180 / 深卡其 137 硬投影。",
      "绿色更浓、对比更强，长时间使用更沉稳克制。"],
     [(35, "字面"), (114, "顶沿高光"), (180, "中影"), (137, "外影"), (22, "暗缝")])

card(876, 772, "04", "终端徽章", "图标友好", g4, 7,
     ["深绿方形徽章 + 浅绿 A 字形 + 暖卡其“光标”下划条，搭配浅绿单影字标。",
      "自带图标属性，适合窗口图标、启动画面或紧凑顶栏。"],
     [(22, "徽章底"), (114, "字形 / 字面"), (180, "下划 / 投影")])

# ---------- footer ----------
text(44, H - 62, "所有色块均为 xterm-256 色号：22 35 42 78 114 121 137 180 196 241 244 252", 16, FAINT)
right = "AISUAN TUI · 方案示意 · 未应用"
text(W - 44 - text_w(right, 16), H - 62, right, 16, FAINT)

img.save(OUT)
print("wrote", OUT, img.size)
