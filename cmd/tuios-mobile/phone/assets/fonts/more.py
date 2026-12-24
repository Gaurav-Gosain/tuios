#!/usr/bin/env python3
"""Makes TuiosMore-Regular.ttf: the symbols that JetBrains Mono does not have,
from four Noto fonts, each scaled to one terminal cell.

    python3 more.py /usr/share/fonts/noto

It needs fontTools, and JetBrainsMono-400.ttf as released: run it before
chat.py. The Noto fonts and the result are under the SIL Open Font
License 1.1 (Noto-OFL.txt).
"""
import os
import sys
import unicodedata

from fontTools.fontBuilder import FontBuilder
from fontTools.pens.boundsPen import BoundsPen
from fontTools.pens.transformPen import TransformPen
from fontTools.pens.ttGlyphPen import TTGlyphPen
from fontTools.pens.recordingPen import DecomposingRecordingPen
from fontTools.ttLib import TTFont

SOURCES = ["NotoSansSymbols2-Regular.ttf", "NotoSansSymbols-Regular.ttf", "NotoSansMath-Regular.ttf", "NotoSans-Regular.ttf"]
RANGES = [(0x2010, 0x27FF), (0x2900, 0x2BFF), (0x1F780, 0x1F8FF), (0x1FB3C, 0x1FBFF)]
MIDDLE = 357
AXIS = 365
LARGER = {0x23F4: 1.5, 0x23F5: 1.5, 0x23F6: 1.5, 0x23F7: 1.5}

here = os.path.dirname(os.path.abspath(__file__))
mono = TTFont(os.path.join(here, "JetBrainsMono-400.ttf"))
have = set(mono.getBestCmap())
upem = mono["head"].unitsPerEm
cell = mono["hmtx"][mono.getBestCmap()[ord("M")]][0]
hhea = mono["hhea"]

glyphs, widths, cmap = {}, {}, {}
empty = TTGlyphPen(None)
glyphs[".notdef"], widths[".notdef"] = empty.glyph(), (cell, 0)
for name in SOURCES:
    font = TTFont(os.path.join(sys.argv[1], name))
    assert font["head"].unitsPerEm == upem
    source, best = font.getGlyphSet(), font.getBestCmap()
    for a, z in RANGES:
        for c in range(a, z + 1):
            if c in have or c in cmap or c not in best or unicodedata.category(chr(c)) in ("Cn", "Cf", "Zs", "Zl", "Zp"):
                continue
            bounds = BoundsPen(source)
            source[best[c]].draw(bounds)
            if bounds.bounds is None:
                continue
            x0, y0, x1, y1 = bounds.bounds
            fit = min(LARGER.get(c, 1), (cell - 20) / (x1 - x0), 900 / (y1 - y0))
            advance = source[best[c]].width
            middle = (x0 + x1) / 2
            if fit == 1 and c not in LARGER and 0 < advance <= cell:
                middle = advance / 2
            rec = DecomposingRecordingPen(source)
            source[best[c]].draw(rec)
            pen = TTGlyphPen(None)
            rec.replay(TransformPen(pen, (fit, 0, 0, fit, cell / 2 - middle * fit, AXIS - ((y0 + y1) / 2 if c in LARGER else MIDDLE) * fit)))
            glyph = "u%04X" % c
            glyphs[glyph], cmap[c] = pen.glyph(), glyph
            glyphs[glyph].recalcBounds(None)
            widths[glyph] = (cell, getattr(glyphs[glyph], "xMin", 0))

fb = FontBuilder(upem, isTTF=True)
fb.setupGlyphOrder(list(glyphs))
fb.setupCharacterMap(cmap)
fb.setupGlyf(glyphs)
fb.setupHorizontalMetrics(widths)
fb.setupHorizontalHeader(ascent=hhea.ascent, descent=hhea.descent, lineGap=hhea.lineGap)
fb.setupNameTable({
    "familyName": "Tuios More", "styleName": "Regular",
    "copyright": "Copyright The Noto Project Authors (https://github.com/notofonts)",
    "licenseDescription": "This Font Software is licensed under the SIL Open Font License, Version 1.1.",
    "licenseInfoURL": "https://openfontlicense.org",
})
os2 = mono["OS/2"]
fb.setupOS2(sTypoAscender=os2.sTypoAscender, sTypoDescender=os2.sTypoDescender, sTypoLineGap=os2.sTypoLineGap,
            usWinAscent=os2.usWinAscent, usWinDescent=os2.usWinDescent)
fb.setupPost(keepGlyphNames=False, isFixedPitch=1)
fb.font["head"].created = fb.font["head"].modified = 0
fb.font.recalcTimestamp = False
fb.save(os.path.join(here, "TuiosMore-Regular.ttf"))
print(len(cmap), "characters")
