#!/usr/bin/env python3
"""Render AISUAN green + accent color-pairing concepts (non-khaki accents)."""
import re
from PIL import Image, ImageDraw, ImageFont

ROOT = "/root/cli-aisuan"
OUT = "/root/cli-aisuan/acceptance/logo-proposals/green-pairings.png"

HEX = {
    22: "#005F00", 31: "#0087AF", 35: "#00AF5F", 42: "#00D787", 78: "#5FD787",
    81: "#5FD7FF", 97: "#875FAF", 114: "#87D787", 121: "#87FFAF", 137: "#AF875F",
    141: "#AF87FF", 148: "#AFD700", 162: "#D70087", 166: "#D75F00", 180: "#D7AF87",
    190: "#D7FF00", 196: "#FF0000", 205: "#FF5FAF", 209: "#FF875F", 241: "#626262",
    244: "#808080", 252: "#D0D0D0",
}

def rgb(code):
    h = HEX[code].lstrip("#")
    return tuple(int(h[i:i + 2], 16) for i in (0, 2, 4))

WQY = "/usr/share/fonts/truetype/wqy/wqy-zenhei.ttc"
MONO = "/usr/share/fonts/truetype/dejavu/DejaVuSansMono-Bold.ttf"

def font(sz, mono=False):
    return ImageFont.truetype(MONO if mono else WQY, sz)

# real glyphs from logo.go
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

def relief_grid(acc_mid, acc_dark):
    """墨绿浮雕: 35 deep face + 114 top-edge highlight + accent 3-step shadow."""
    g = blank(faceW + 3, faceH + 3)
    for dx, dy, c in ((3, 3, acc_dark), (2, 2, acc_mid), (1, 1, 22)):
        for y in range(faceH):
            for x in range(faceW):
                if face[y][x]:
                    put(g, x + dx, y + dy, c)
    for y in range(faceH):
        for x in range(faceW):
            if face[y][x]:
                top = y == 0 or not face[y - 1][x]
                put(g, x, y, 114 if top else 35)
    return g

PAIRINGS = [
    dict(num="01", name="珊瑚橙", tag="活力互补", al=209, ad=166,
         desc=["暖橙 209 / 暗橙 166 接替卡其做硬投影与高亮；",
               "与深绿强互补，最有活力，但仍以绿色压住画面。"]),
    dict(num="02", name="冰蓝", tag="清爽科技", al=81, ad=31,
         desc=["冰蓝 81 / 深青 31 做投影与高亮；同属冷色系，",
               "清爽、科技感强，适合长时间工作的终端界面。"]),
    dict(num="03", name="薰衣草紫", tag="未来感", al=141, ad=97,
         desc=["薰衣草紫 141 / 暗紫 97 做投影与高亮；绿紫搭配",
               "更有未来感和辨识度，建议只用于点睛与选中态。"]),
    dict(num="04", name="莓果粉", tag="大胆辨识", al=205, ad=162,
         desc=["莓果粉 205 / 暗莓 162；对比强烈、风格张扬，",
               "适合希望品牌更有冲击力和记忆点的情况。"]),
    dict(num="05", name="银白", tag="极简终端", al=252, ad=244,
         desc=["银白 252 / 中灰 244，不引入第二彩色；",
               "最克制、最接近原生终端工具，红色仍只留给错误。"]),
    dict(num="06", name="青柠黄", tag="高能脉冲", al=190, ad=148,
         desc=["青柠黄 190 / 暗黄绿 148；绿黄同系、能量很足，",
               "年轻有冲劲，但大面积使用容易视觉疲劳。"]),
]

W, H = 1720, 1480
BG = (10, 13, 11)
CARD = (17, 23, 19)
CARD_LINE = (37, 53, 44)
TEXT = (232, 242, 235)
MUTED = (146, 164, 153)
FAINT = (101, 118, 108)
INK = (10, 13, 11)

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

def pair_chip(x, y, c1, c2, label, sz=15):
    d.rectangle([x, y, x + 17, y + 17], fill=rgb(c1))
    d.rectangle([x + 19, y, x + 36, y + 17], fill=rgb(c2))
    d.rectangle([x, y, x + 36, y + 17], outline=(49, 65, 56), width=1)
    d.text((x + 44, y - 1), label, font=font(sz), fill=(190, 204, 194))
    return x + 44 + int(d.textlength(label, font=font(sz)))

def single_chip(x, y, c, label, sz=15):
    d.rectangle([x, y, x + 17, y + 17], fill=rgb(c))
    d.rectangle([x, y, x + 17, y + 17], outline=(49, 65, 56), width=1)
    d.text((x + 24, y - 1), label, font=font(sz), fill=(190, 204, 194))
    return x + 24 + int(d.textlength(label, font=font(sz)))

def tui_strip(x, y, w, p):
    al, ad = p["al"], p["ad"]
    h = 284
    d.rounded_rectangle([x, y, x + w, y + h], radius=12, fill=(9, 12, 10), outline=(31, 45, 37), width=1)
    text(x + 16, y + 12, "TUI 搭配预览 · 新主色替换卡其", 15, rgb(241))
    text(x + 16, y + 38, "AISUAN 交付工具链 · TUI 六分区", 20, rgb(35))
    # section + badges
    rx = x + 16
    f18 = font(18)
    s = "交付流程分区"
    d.text((rx, y + 74), s, font=f18, fill=rgb(114), stroke_width=1, stroke_fill=rgb(114))
    rx += int(d.textlength(s, font=f18)) + 14
    for s, c, bw in (("[已完成]", rgb(42), 0), ("[进行中]", rgb(al), 1), ("[待开始]", rgb(244), 0)):
        d.text((rx, y + 74), s, font=f18, fill=c, stroke_width=bw, stroke_fill=c)
        rx += int(d.textlength(s, font=f18)) + 8
    # hint + error
    rx = x + 16
    for s, c in (("提示：下一分区 ", rgb(al)), ("Z2 环境预检", rgb(al)), ("   ·   ", rgb(241)),
                 ("错误 196", rgb(196))):
        d.text((rx, y + 108), s, font=f18, fill=c)
        rx += int(d.textlength(s, font=f18))
    # skipped pill with dark accent bg
    f16 = font(16)
    s = "已跳过"
    pw = int(d.textlength(s, font=f16)) + 24
    d.rounded_rectangle([x + 16, y + 148, x + 16 + pw, y + 176], radius=8, fill=rgb(ad))
    d.text((x + 16 + 12, y + 151), s, font=f16, fill=INK, stroke_width=1, stroke_fill=INK)
    text(x + 16 + pw + 12, y + 151, "新主色也用于选中 / 跳过 / 提示强调", 15, rgb(180) if False else (156, 172, 161))
    # divider + legend
    d.line([x + 14, y + 192, x + w - 14, y + 192], fill=(26, 38, 31), width=1)
    gx = x + 16
    gx = pair_chip(gx, y + 208, 35, 114, "绿 35 / 114 主调", 15) + 16
    gx = pair_chip(gx, y + 208, al, ad, f"新主色 {al} / {ad}", 15) + 16
    single_chip(gx, y + 208, 22, "暗缝", 15)
    text(x + 16, y + 242, "绿色仍是主色，新主色只承担“第二层”的投影与强调。", 15, rgb(241))

def card(x, y, p):
    cw, ch = 528, 602
    al, ad = p["al"], p["ad"]
    d.rounded_rectangle([x, y, x + cw, y + ch], radius=18, fill=CARD, outline=CARD_LINE, width=2)
    text(x + 24, y + 22, p["num"], 18, rgb(ad if ad != 244 else 244), mono=True)
    # ensure readable number color: use accent mid for dark outer codes
    d.rectangle([x + 24, y + 22, x + 44, y + 44], fill=CARD)
    text(x + 24, y + 22, p["num"], 18, rgb(al if al != 252 else 244), mono=True)
    text(x + 54, y + 14, p["name"], 29, rgb(114), bold=1)
    tw = text_w(p["tag"], 15)
    tw_box = tw + 26
    d.rounded_rectangle([x + cw - 24 - tw_box, y + 20, x + cw - 24, y + 48], radius=14,
                        fill=(24, 36, 29), outline=(43, 64, 51), width=1)
    text(x + cw - 24 - tw_box + 13, y + 25, p["tag"], 15, rgb(al if al != 252 else 252))
    # logo (墨绿浮雕 form, only accent changes)
    draw_grid(relief_grid(al, ad), x + cw // 2, y + 72, 6)
    # description
    f18 = font(18)
    for i, ln in enumerate(p["desc"]):
        d.text((x + 24, y + 174 + i * 27), ln, font=f18, fill=(200, 214, 205))
    # palette swatches
    gx = x + 24
    gx = pair_chip(gx, y + 242, 35, 114, "35 / 114 字面", 15) + 16
    gx = pair_chip(gx, y + 242, al, ad, f"{al} / {ad} 新主色", 15) + 16
    single_chip(gx, y + 242, 22, "22 暗缝", 15)
    # TUI preview strip
    tui_strip(x + 24, y + 290, cw - 48, p)

# ---------- header ----------
d.rectangle([44, 40, 49, 56], fill=rgb(35))
text(60, 38, "AISUAN · 绿色搭档配色探索", 18, rgb(209))
tx = 44
for s, c in (("【aisuan】", rgb(114)), ("绿色 × 其他颜色 · 配色方案图", (235, 244, 238))):
    d.text((tx, 66), s, font=font(41), fill=c, stroke_width=1, stroke_fill=c)
    tx += int(d.textlength(s, font=font(41)))
text(44, 124, "不再限定卡其色 · 以“墨绿浮雕”字标为底板，仅更换第二主色 · 256 色终端实机色号 · 方案示意，尚未写入代码", 18, MUTED)
d.line([44, 162, W - 44, 162], fill=(36, 52, 43), width=1)

# ---------- 3x2 cards ----------
X0, Y0, CW, CH, GAPX, GAPY = 44, 184, 528, 602, 24, 24
for i, p in enumerate(PAIRINGS):
    cx = X0 + (i % 3) * (CW + GAPX)
    cy = Y0 + (i // 3) * (CH + GAPY)
    card(cx, cy, p)

# ---------- footer ----------
text(44, H - 52, "配色色号：22 / 31 / 35 / 42 / 81 / 97 / 114 / 141 / 148 / 162 / 166 / 190 / 196 / 205 / 209 / 244 / 252", 15, FAINT)
right = "绿色主调固定 · 新主色按方案替换"
text(W - 44 - text_w(right, 15), H - 52, right, 15, FAINT)

img.save(OUT)
print("wrote", OUT, img.size)
