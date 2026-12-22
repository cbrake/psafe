#!/usr/bin/env python3
"""Render a terminal capture with ANSI colors (tmux capture-pane -e) as SVG.

Usage: ansi2svg.py COLS ROWS < capture.txt > out.svg
"""

import re
import sys
from html import escape

FONT = "JetBrains Mono, Menlo, Consolas, monospace"
SIZE = 14  # font size, px
CW = 8.4  # cell width, px
CH = 20  # cell height, px
PAD = 16  # padding around the text, px
BAR = 28  # title bar height, px

BG = "#1c1e2e"
FG = "#e4e6f0"
PALETTE = [
    "#2a2d40", "#ec6b6b", "#5cb860", "#e0a83a",
    "#8f99e0", "#c792ea", "#4fbfb6", "#e4e6f0",
    "#7a809c", "#f28b8b", "#7ccc7f", "#ecbe62",
    "#aab2ee", "#d6a8f0", "#72d2ca", "#ffffff",
]


def color256(n):
    if n < 16:
        return PALETTE[n]
    if n < 232:
        n -= 16
        steps = [0, 95, 135, 175, 215, 255]
        r, g, b = steps[n // 36], steps[n // 6 % 6], steps[n % 6]
        return f"#{r:02x}{g:02x}{b:02x}"
    v = 8 + (n - 232) * 10
    return f"#{v:02x}{v:02x}{v:02x}"


class Style:
    def __init__(self):
        self.reset()

    def reset(self):
        self.fg = None
        self.bg = None
        self.bold = False
        self.dim = False
        self.italic = False
        self.underline = False
        self.reverse = False

    def key(self):
        return (self.fg, self.bg, self.bold, self.dim, self.italic,
                self.underline, self.reverse)

    def apply(self, params):
        p = [int(x) if x else 0 for x in params.split(";")] if params else [0]
        i = 0
        while i < len(p):
            c = p[i]
            if c == 0:
                self.reset()
            elif c == 1:
                self.bold = True
            elif c == 2:
                self.dim = True
            elif c == 3:
                self.italic = True
            elif c == 4:
                self.underline = True
            elif c == 7:
                self.reverse = True
            elif c == 22:
                self.bold = self.dim = False
            elif c == 23:
                self.italic = False
            elif c == 24:
                self.underline = False
            elif c == 27:
                self.reverse = False
            elif 30 <= c <= 37:
                self.fg = PALETTE[c - 30]
            elif 90 <= c <= 97:
                self.fg = PALETTE[c - 90 + 8]
            elif c == 39:
                self.fg = None
            elif 40 <= c <= 47:
                self.bg = PALETTE[c - 40]
            elif 100 <= c <= 107:
                self.bg = PALETTE[c - 100 + 8]
            elif c == 49:
                self.bg = None
            elif c in (38, 48) and i + 1 < len(p):
                if p[i + 1] == 5 and i + 2 < len(p):
                    col = color256(p[i + 2])
                    i += 2
                elif p[i + 1] == 2 and i + 4 < len(p):
                    col = "#%02x%02x%02x" % tuple(p[i + 2:i + 5])
                    i += 4
                else:
                    col = None
                if c == 38:
                    self.fg = col
                else:
                    self.bg = col
            i += 1


def parse(lines, cols):
    """Return rows of (style key, char) cells."""
    grid = []
    st = Style()
    for line in lines:
        row = []
        for m in re.finditer(r"\x1b\[([0-9;]*)m|\x1b\[[0-9;?]*[A-Za-z]|(.)", line):
            if m.group(2) is not None:
                if len(row) < cols:
                    row.append((st.key(), m.group(2)))
            elif m.group(1) is not None:
                st.apply(m.group(1))
        grid.append(row)
    return grid


def render(grid, cols, rows):
    w = round(cols * CW + 2 * PAD)
    h = round(rows * CH + 2 * PAD + BAR)
    out = [
        f'<svg xmlns="http://www.w3.org/2000/svg" width="{w}" height="{h}" viewBox="0 0 {w} {h}">',
        f'<rect width="{w}" height="{h}" rx="8" fill="{BG}"/>',
        f'<rect width="{w}" height="{BAR}" rx="8" fill="#262938"/>',
        f'<rect y="{BAR - 8}" width="{w}" height="8" fill="#262938"/>',
    ]
    for i, c in enumerate(("#ec6b6b", "#e0a83a", "#5cb860")):
        out.append(f'<circle cx="{18 + i * 20}" cy="{BAR / 2}" r="6" fill="{c}"/>')
    out.append(f'<g font-family="{FONT}" font-size="{SIZE}" xml:space="preserve">')

    for y, row in enumerate(grid[:rows]):
        ty = BAR + PAD + y * CH
        x = 0
        while x < len(row):
            key = row[x][0]
            start = x
            while x < len(row) and row[x][0] == key:
                x += 1
            text = "".join(ch for _, ch in row[start:x])
            fg, bg, bold, dim, italic, underline, reverse = key
            fg, bg = fg or FG, bg
            if reverse:
                fg, bg = bg or BG, fg
            px = PAD + start * CW
            n = x - start
            if bg:
                out.append(f'<rect x="{px:.1f}" y="{ty}" width="{n * CW:.1f}" height="{CH}" fill="{bg}"/>')
            if not text.strip():
                continue
            attrs = f'x="{px:.1f}" y="{ty + CH * 0.72:.1f}" fill="{fg}"'
            attrs += f' textLength="{n * CW:.1f}" lengthAdjust="spacingAndGlyphs"'
            if bold:
                attrs += ' font-weight="bold"'
            if dim:
                attrs += ' opacity="0.6"'
            if italic:
                attrs += ' font-style="italic"'
            if underline:
                attrs += ' text-decoration="underline"'
            out.append(f"<text {attrs}>{escape(text)}</text>")
    out.append("</g></svg>")
    return "\n".join(out) + "\n"


def main():
    cols, rows = int(sys.argv[1]), int(sys.argv[2])
    lines = sys.stdin.read().split("\n")
    sys.stdout.write(render(parse(lines, cols), cols, rows))


if __name__ == "__main__":
    main()
