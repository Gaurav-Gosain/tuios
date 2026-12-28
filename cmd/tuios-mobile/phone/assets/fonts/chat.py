#!/usr/bin/env python3
"""Adds to Inter and JetBrains Mono the symbols that agents print and that the
fonts do not have. Android looks in one family of the app for a text, so a
symbol of a conversation must be in the font of the conversation.

    python3 chat.py

It needs fontTools, and TuiosMore-Regular.ttf from more.py. It adds nothing to
a font that has the symbols. All the fonts are under the SIL Open Font License
1.1 (Inter-OFL.txt, JetBrainsMono-OFL.txt, Noto-OFL.txt).
"""
import os
import unicodedata

from fontTools.pens.recordingPen import DecomposingRecordingPen
from fontTools.pens.transformPen import TransformPen
from fontTools.pens.ttGlyphPen import TTGlyphPen
from fontTools.ttLib import TTFont

FONTS = ["Inter-400.ttf", "Inter-500.ttf", "Inter-600.ttf", "JetBrainsMono-400.ttf", "JetBrainsMono-700.ttf"]
RANGES = [(0x2190, 0x2426), (0x2500, 0x29FF), (0x2B00, 0x2BFF)]
DOTS = [(0, 0), (0, 1), (0, 2), (1, 0), (1, 1), (1, 2), (0, 3), (1, 3)]

here = os.path.dirname(os.path.abspath(__file__))
sources = [TTFont(os.path.join(here, name)) for name in ("JetBrainsMono-400.ttf", "TuiosMore-Regular.ttf")]
tables = [(font.getGlyphSet(), font.getBestCmap()) for font in sources]
upem = sources[0]["head"].unitsPerEm
cell = sources[0]["hmtx"][sources[0].getBestCmap()[ord("M")]][0]


def braille(pen, bits):
    for bit, (column, row) in enumerate(DOTS):
        if not bits >> bit & 1:
            continue
        x, y, r, k = cell * (0.3 + 0.4 * column), 710 - 230 * row, 62, 34
        pen.moveTo((x - r, y))
        pen.qCurveTo((x - r, y + k), (x - k, y + r), (x, y + r))
        pen.qCurveTo((x + k, y + r), (x + r, y + k), (x + r, y))
        pen.qCurveTo((x + r, y - k), (x + k, y - r), (x, y - r))
        pen.qCurveTo((x - k, y - r), (x - r, y - k), (x - r, y))
        pen.closePath()


def draw(c):
    rec = DecomposingRecordingPen(tables[0][0])
    if 0x2800 <= c <= 0x28FF:
        braille(rec, c - 0x2800)
        return rec
    for glyphs, cmap in tables:
        if c in cmap:
            rec = DecomposingRecordingPen(glyphs)
            glyphs[cmap[c]].draw(rec)
            return rec


for name in FONTS:
    path = os.path.join(here, name)
    font = TTFont(path, recalcTimestamp=False)
    scale = font["head"].unitsPerEm / upem
    cmap, order = font.getBestCmap(), font.getGlyphOrder()
    added = {}
    for a, z in RANGES:
        for c in range(a, z + 1):
            if c in cmap or unicodedata.east_asian_width(chr(c)) == "W":
                continue
            rec = draw(c)
            if rec is None:
                continue
            pen = TTGlyphPen(None)
            rec.replay(TransformPen(pen, (scale, 0, 0, scale, 0, 0)))
            added[c] = pen.glyph()
    for c, glyph in added.items():
        glyph.recalcBounds(None)
        key = "sym%04X" % c
        font["glyf"][key] = glyph
        font["hmtx"][key] = (round(cell * scale), getattr(glyph, "xMin", 0))
    for table in font["cmap"].tables:
        if table.isUnicode() and table.format != 14:
            table.cmap.update({c: "sym%04X" % c for c in added})
    if added:
        font.save(path)
    print(name, len(added), "characters added")
