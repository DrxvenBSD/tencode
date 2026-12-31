#!/usr/bin/env python3
"""Build assets/TEncodeIcons.ttf from the five SVG icons in assets/.

Run from the project folder:
    uv run --no-project --with fonttools python tools/build_icon_font.py

The font is monochrome. Terminals draw the glyphs in the current text color,
so T-encode shows each icon in the accent color of its screen.

Code points:
    U+E3E4  encode    (play)
    U+E3E5  cut       (scissors)
    U+E3E6  settings  (gear)
    U+E3E7  help      (question mark)
    U+E3E8  quit      (close)

The code points sit in a Private Use gap that Nerd Fonts leave empty (between
their weather and Seti icons). Nerd Fonts fill most other Private Use code
points with their own glyphs, which would hide the T-encode Icons glyphs.
"""
from __future__ import annotations

import math
import re
import sys
from pathlib import Path
from xml.etree import ElementTree as ET

from fontTools.fontBuilder import FontBuilder
from fontTools.pens.cu2quPen import Cu2QuPen
from fontTools.pens.recordingPen import RecordingPen
from fontTools.pens.roundingPen import RoundingPen
from fontTools.pens.transformPen import TransformPen
from fontTools.pens.ttGlyphPen import TTGlyphPen
from fontTools.svgLib.path import parse_path

ROOT = Path(__file__).resolve().parent.parent
ASSETS = ROOT / "assets"
OUT = ASSETS / "TEncodeIcons.ttf"

FAMILY = "T-encode Icons"
PS_NAME = "TEncodeIcons-Regular"
UNITS_PER_EM = 1000
ADVANCE = 1000
ICON_SIZE = 700  # largest edge of the artwork, in font units
CENTER_X = ADVANCE // 2
CENTER_Y = 380  # roughly the middle of capital letters above the baseline
ASCENT = 800
DESCENT = -200

ICONS = [
    ("encode", 0xE3E4, "play-svgrepo-com.svg"),
    ("cut", 0xE3E5, "scissors-svgrepo-com.svg"),
    ("settings", 0xE3E6, "gear-svgrepo-com.svg"),
    ("help", 0xE3E7, "question-mark-svgrepo-com.svg"),
    ("quit", 0xE3E8, "close-svgrepo-com.svg"),
]

IDENTITY = (1.0, 0.0, 0.0, 1.0, 0.0, 0.0)
TRANSFORM_RE = re.compile(r"(translate|scale|matrix)\s*\(([^)]*)\)")
GO_ICON_RE = re.compile(r'iconFont(\w+)\s*=\s*"\\u([0-9a-fA-F]{4})"')
HEAD_EPOCH = 3850070400  # 2026-01-01T00:00:00Z in OpenType seconds


def multiply(m, n):
    """Return the matrix that applies n first, then m."""
    a1, b1, c1, d1, e1, f1 = m
    a2, b2, c2, d2, e2, f2 = n
    return (
        a1 * a2 + c1 * b2,
        b1 * a2 + d1 * b2,
        a1 * c2 + c1 * d2,
        b1 * c2 + d1 * d2,
        a1 * e2 + c1 * f2 + e1,
        b1 * e2 + d1 * f2 + f1,
    )


def parse_svg_transform(text):
    """Parse translate, scale, and matrix transforms; reject the rest."""
    m = IDENTITY
    rest = text or ""
    for name, args in TRANSFORM_RE.findall(text or ""):
        rest = rest.replace(f"{name}({args})", "")
        nums = [float(v) for v in re.split(r"[\s,]+", args.strip()) if v]
        if name == "translate":
            t = (1.0, 0.0, 0.0, 1.0, nums[0], nums[1] if len(nums) > 1 else 0.0)
        elif name == "scale":
            t = (nums[0], 0.0, 0.0, nums[1] if len(nums) > 1 else nums[0], 0.0, 0.0)
        else:
            t = tuple(nums)
        m = multiply(m, t)
    if rest.strip():
        raise SystemExit(f"unsupported SVG transform: {text!r}")
    return m


def collect_paths(svg_path):
    """Return (d, matrix) for every <path> in the SVG."""
    root = ET.parse(svg_path).getroot()
    found = []

    def walk(el, matrix):
        tag = el.tag.rsplit("}", 1)[-1]
        matrix = multiply(matrix, parse_svg_transform(el.get("transform", "")))
        if tag == "path" and el.get("d"):
            found.append((el.get("d"), matrix))
        for child in el:
            walk(child, matrix)

    walk(root, IDENTITY)
    return found


def load_contours(svg_file):
    """Parse every path of an SVG into closed contours in SVG coordinates."""
    contours = []
    for d, matrix in collect_paths(ASSETS / svg_file):
        rec = RecordingPen()
        parse_path(d, TransformPen(rec, matrix))
        contours.extend(split_contours(rec.value))
    if not contours:
        raise SystemExit(f"no paths found in {svg_file}")
    return contours


def split_contours(ops):
    contours = []
    cur = None
    for op, args in ops:
        if op == "moveTo":
            if cur:
                contours.append(cur)
            cur = [("moveTo", (args[0],))]
        elif op == "closePath":
            if cur:
                cur.append(("closePath", ()))
                contours.append(cur)
                cur = None
        elif op == "endPath":
            if cur:
                contours.append(cur)
                cur = None
        elif op in ("lineTo", "curveTo"):
            if cur is None:
                raise SystemExit(f"{op} without moveTo")
            cur.append((op, tuple(args)))
        else:
            raise SystemExit(f"unsupported path command: {op}")
    if cur:
        contours.append(cur)
    for contour in contours:
        if contour[-1][0] != "closePath":
            contour.append(("closePath", ()))
    return contours


def transform_contours(contours, m):
    a, b, c, d, e, f = m

    def tp(p):
        x, y = p
        return (a * x + c * y + e, b * x + d * y + f)

    out = []
    for contour in contours:
        nc = []
        for op, args in contour:
            if op == "closePath":
                nc.append((op, ()))
            else:
                nc.append((op, tuple(tp(p) for p in args)))
        out.append(nc)
    return out


def flatten_contour(contour, steps=12):
    pts = []
    cur = None
    for op, args in contour:
        if op == "moveTo":
            cur = args[0]
            pts.append(cur)
        elif op == "lineTo":
            cur = args[-1]
            pts.append(cur)
        elif op == "curveTo":
            if len(args) != 3:
                raise SystemExit("only single cubic curveTo segments are supported")
            p0 = cur
            c1, c2, p1 = args
            for i in range(1, steps + 1):
                t = i / steps
                mt = 1.0 - t
                x = mt**3 * p0[0] + 3 * mt * mt * t * c1[0] + 3 * mt * t * t * c2[0] + t**3 * p1[0]
                y = mt**3 * p0[1] + 3 * mt * mt * t * c1[1] + 3 * mt * t * t * c2[1] + t**3 * p1[1]
                pts.append((x, y))
            cur = p1
    return pts


def polygon_area(poly):
    area = 0.0
    n = len(poly)
    for i in range(n):
        x1, y1 = poly[i]
        x2, y2 = poly[(i + 1) % n]
        area += x1 * y2 - x2 * y1
    return area / 2.0


def point_in_polygon(pt, poly):
    x, y = pt
    inside = False
    n = len(poly)
    for i in range(n):
        x1, y1 = poly[i]
        x2, y2 = poly[(i + 1) % n]
        if (y1 > y) != (y2 > y):
            if x < x1 + (y - y1) * (x2 - x1) / (y2 - y1):
                inside = not inside
    return inside


def reverse_contour(contour):
    """Return the same closed contour drawn in the opposite direction."""
    start = contour[0][1][0]
    segs = []
    prev = start
    last = start
    for op, args in contour[1:]:
        if op == "closePath":
            continue
        if op == "lineTo":
            end = args[-1]
            segs.append(("lineTo", (prev,)))
        elif op == "curveTo":
            c1, c2, end = args
            segs.append(("curveTo", (c2, c1, prev)))
        else:
            raise SystemExit(f"cannot reverse path command: {op}")
        prev = end
        last = end
    segs.reverse()
    return [("moveTo", (last,))] + segs + [("closePath", ())]


def make_glyph(svg_file):
    """Convert one SVG into a TTGlyph plus its left side bearing."""
    contours = load_contours(svg_file)

    xs = []
    ys = []
    for contour in contours:
        for x, y in flatten_contour(contour):
            xs.append(x)
            ys.append(y)
    minx, maxx = min(xs), max(xs)
    miny, maxy = min(ys), max(ys)
    w = maxx - minx
    h = maxy - miny
    if w <= 0 or h <= 0:
        raise SystemExit(f"empty artwork in {svg_file}")
    scale = ICON_SIZE / max(w, h)
    cx = (minx + maxx) / 2.0
    cy = (miny + maxy) / 2.0
    # SVG y points down; font y points up. Center the artwork in the advance.
    fm = (scale, 0.0, 0.0, -scale, CENTER_X - cx * scale, CENTER_Y + cy * scale)
    contours = transform_contours(contours, fm)

    polys = [flatten_contour(c) for c in contours]
    areas = [polygon_area(p) for p in polys]
    base_index = max(range(len(areas)), key=lambda i: abs(areas[i]))
    base = math.copysign(1.0, areas[base_index])

    tt_pen = TTGlyphPen(None)
    pen = Cu2QuPen(RoundingPen(tt_pen), max_err=1.0)

    for i, contour in enumerate(contours):
        depth = 0
        test = polys[i][0]
        for j, poly in enumerate(polys):
            if j != i and abs(areas[j]) > abs(areas[i]) and point_in_polygon(test, poly):
                depth += 1
        want = base if depth % 2 == 0 else -base
        ops = contour
        if math.copysign(1.0, areas[i]) != want:
            ops = reverse_contour(contour)
        for op, args in ops:
            if op == "moveTo":
                pen.moveTo(args[0])
            elif op == "lineTo":
                pen.lineTo(args[0])
            elif op == "curveTo":
                pen.curveTo(*args)
            elif op == "closePath":
                pen.closePath()

    glyph = tt_pen.glyph()
    glyph.recalcBounds(None)
    return glyph, glyph.xMin


# check_sync fails when icons.go and ICONS disagree on the code points, so the
# app and the font cannot drift apart.
def check_sync():
    go_file = ROOT / "icons.go"
    if not go_file.exists():
        return
    text = go_file.read_text(encoding="utf-8")
    go = {name.lower(): int(cp, 16) for name, cp in GO_ICON_RE.findall(text)}
    py = {name: cp for name, cp, _ in ICONS}
    if go != py:
        raise SystemExit(f"icons.go {go} and build_icon_font.py {py} differ; update both")


def main():
    check_sync()
    fb = FontBuilder(UNITS_PER_EM, isTTF=True)
    glyph_order = [".notdef"] + [name for name, _, _ in ICONS]
    fb.setupGlyphOrder(glyph_order)
    fb.setupCharacterMap({cp: name for name, cp, _ in ICONS})

    glyphs = {".notdef": TTGlyphPen(None).glyph()}
    metrics = {".notdef": (ADVANCE, 0)}
    for name, cp, svg_file in ICONS:
        glyph, x_min = make_glyph(svg_file)
        glyphs[name] = glyph
        metrics[name] = (ADVANCE, int(round(x_min)))
        print(f"{name:<9} U+{cp:04X}  {svg_file}  bbox=({glyph.xMin},{glyph.yMin})-({glyph.xMax},{glyph.yMax})")

    fb.setupGlyf(glyphs)
    fb.setupHorizontalMetrics(metrics)
    fb.setupHorizontalHeader(ascent=ASCENT, descent=DESCENT, lineGap=0)
    fb.setupNameTable(
        {
            "familyName": FAMILY,
            "styleName": "Regular",
            "uniqueFontIdentifier": f"{FAMILY} Regular 1.0",
            "fullName": f"{FAMILY} Regular",
            "version": "Version 1.0",
            "psName": PS_NAME,
        }
    )
    fb.setupOS2(
        sTypoAscender=ASCENT,
        sTypoDescender=DESCENT,
        sTypoLineGap=0,
        usWinAscent=ASCENT,
        usWinDescent=-DESCENT,
    )
    fb.setupPost()
    # Pin the timestamps so a rebuild from the same SVGs gives the same bytes.
    fb.updateHead(created=HEAD_EPOCH, modified=HEAD_EPOCH)
    fb.save(OUT)
    print(f"wrote {OUT.relative_to(ROOT)} ({OUT.stat().st_size} bytes)")

    from fontTools.ttLib import TTFont

    font = TTFont(OUT)
    print("tables:", " ".join(sorted(font.keys())))
    for cp, name in sorted(font.getBestCmap().items()):
        print(f"cmap U+{cp:04X} -> {name}")


if __name__ == "__main__":
    sys.exit(main())
