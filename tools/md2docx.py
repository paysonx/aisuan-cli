#!/usr/bin/env python3
"""把 AISUAN 说明书 Markdown 转成排版过的 .docx。

用法: .venv/bin/python tools/md2docx.py <input.md> <output.docx>
"""
import re
import sys

from docx import Document
from docx.shared import Pt, Inches, RGBColor
from docx.oxml.ns import qn
from docx.oxml import OxmlElement

EAST_ASIA = "Microsoft YaHei"
ASCII = "Calibri"
MONO = "Consolas"

INLINE = re.compile(r"(\*\*.+?\*\*|`[^`]+`|\*[^*\s][^*]*\*)")


def set_run_font(run, ascii_font=ASCII, east_asia=EAST_ASIA, size=None, bold=None):
    run.font.name = ascii_font
    rPr = run._element.get_or_add_rPr()
    rFonts = rPr.find(qn("w:rFonts"))
    if rFonts is None:
        rFonts = OxmlElement("w:rFonts")
        rPr.append(rFonts)
    rFonts.set(qn("w:ascii"), ascii_font)
    rFonts.set(qn("w:hAnsi"), ascii_font)
    rFonts.set(qn("w:eastAsia"), east_asia)
    if size is not None:
        run.font.size = Pt(size)
    if bold is not None:
        run.bold = bold


def add_rich_text(paragraph, text, base_size=None):
    """处理 **加粗**、`行内代码`、<br> 换行。"""
    segments = text.split("<br>")
    for si, seg in enumerate(segments):
        if si > 0:
            paragraph.add_run().add_break()
        for part in INLINE.split(seg):
            if not part:
                continue
            if part.startswith("**") and part.endswith("**") and len(part) > 4:
                run = paragraph.add_run(part[2:-2])
                set_run_font(run, size=base_size, bold=True)
            elif part.startswith("`") and part.endswith("`") and len(part) > 2:
                run = paragraph.add_run(part[1:-1])
                set_run_font(run, ascii_font=MONO, east_asia=MONO, size=base_size)
            elif part.startswith("*") and part.endswith("*") and len(part) > 2:
                run = paragraph.add_run(part[1:-1])
                set_run_font(run, size=base_size)
                run.italic = True
            else:
                run = paragraph.add_run(part)
                set_run_font(run, size=base_size)
    return paragraph


def add_code_line(doc, line):
    p = doc.add_paragraph()
    p.paragraph_format.space_before = Pt(0)
    p.paragraph_format.space_after = Pt(0)
    run = p.add_run(line if line else " ")
    set_run_font(run, ascii_font=MONO, east_asia=MONO, size=9)
    shd = OxmlElement("w:shd")
    shd.set(qn("w:val"), "clear")
    shd.set(qn("w:fill"), "F2F2F2")
    p._p.get_or_add_pPr().append(shd)
    return p


def make_table(doc, rows):
    ncols = max(len(r) for r in rows)
    table = doc.add_table(rows=len(rows), cols=ncols)
    table.style = "Table Grid"
    for i, row in enumerate(rows):
        for j in range(ncols):
            cell = table.cell(i, j)
            cell.text = ""
            para = cell.paragraphs[0]
            cell_text = row[j] if j < len(row) else ""
            add_rich_text(para, cell_text, base_size=9)
            if i == 0:
                for run in para.runs:
                    run.bold = True
    return table


def main(md_path, docx_path):
    with open(md_path, "r", encoding="utf-8") as f:
        lines = f.read().split("\n")

    doc = Document()
    normal = doc.styles["Normal"]
    normal.font.name = ASCII
    normal.font.size = Pt(10.5)
    normal._element.get_or_add_rPr().get_or_add_rFonts().set(qn("w:eastAsia"), EAST_ASIA)

    sizes = {1: 16, 2: 14, 3: 12, 4: 11, 5: 11, 6: 11}

    i, n = 0, len(lines)
    while i < n:
        line = lines[i]
        stripped = line.strip()

        # 代码块
        if stripped.startswith("```"):
            i += 1
            while i < n and not lines[i].strip().startswith("```"):
                add_code_line(doc, lines[i])
                i += 1
            i += 1  # 跳过结束 ```
            continue

        # 水平线
        if stripped == "---":
            i += 1
            continue

        # 标题
        m = re.match(r"^(#{1,6})\s+(.*)$", stripped)
        if m:
            level = len(m.group(1))
            h = doc.add_heading("", level=level)
            add_rich_text(h, m.group(2), base_size=sizes.get(level, 11))
            i += 1
            continue

        # 引用块
        if stripped.startswith(">"):
            p = doc.add_paragraph()
            p.paragraph_format.left_indent = Inches(0.3)
            add_rich_text(p, stripped.lstrip(">").strip(), base_size=10)
            for run in p.runs:
                run.italic = True
            i += 1
            continue

        # 表格
        if stripped.startswith("|"):
            table_lines = []
            while i < n and lines[i].strip().startswith("|"):
                table_lines.append(lines[i].strip())
                i += 1
            rows = []
            for tl in table_lines:
                cells = [c.strip() for c in tl.strip("|").split("|")]
                if cells and all(re.fullmatch(r":?-{2,}:?", c) for c in cells):
                    continue  # 分隔行
                rows.append(cells)
            if rows:
                make_table(doc, rows)
            doc.add_paragraph()
            continue

        # 列表
        m = re.match(r"^(\s*)([-*]|\d+\.)\s+(.*)$", line)
        if m:
            style = "List Bullet" if m.group(2) in ("-", "*") else "List Number"
            p = doc.add_paragraph(style=style)
            add_rich_text(p, m.group(3), base_size=10.5)
            i += 1
            continue

        # 空行
        if stripped == "":
            i += 1
            continue

        # 普通段落
        p = doc.add_paragraph()
        add_rich_text(p, stripped, base_size=10.5)
        i += 1

    doc.save(docx_path)
    print(f"wrote {docx_path}")


if __name__ == "__main__":
    main(sys.argv[1], sys.argv[2])
