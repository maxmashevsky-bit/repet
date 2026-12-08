"""Build Repet Sans Medium with Python 3.11+ and fonttools[woff], skia-pathops."""

from datetime import datetime, timezone
from pathlib import Path
from unicodedata import category

import pathops
from fontTools import agl
from fontTools.feaLib.builder import addOpenTypeFeaturesFromString
from fontTools.fontBuilder import FontBuilder
from fontTools.misc.roundTools import otRound
from fontTools.pens.areaPen import AreaPen
from fontTools.pens.cu2quPen import Cu2QuPen
from fontTools.pens.recordingPen import RecordingPen
from fontTools.pens.reverseContourPen import ReverseContourPen
from fontTools.pens.transformPen import TransformPen
from fontTools.pens.ttGlyphPen import TTGlyphPen
from fontTools.svgLib.path import parse_path

from outlines import GLYPHS, glyph

UNITS = 1000
CAP_HEIGHT = 708
X_HEIGHT = 526
ASCENT = 1000
DESCENT = -260
OUTPUT_DIR = Path(__file__).resolve().parent
STEM = "RepetSans-Medium"


def glyph_name(char):
    return agl.UV2AGL.get(ord(char), f"uni{ord(char):04X}")


def true_type_outline(outlines):
    outline = pathops.Path()
    destination = outline.getPen()
    for path, transform in outlines:
        is_hole = path.startswith("!")
        commands = RecordingPen()
        parse_path(path.removeprefix("!"), TransformPen(commands, transform))
        area = AreaPen()
        commands.replay(area)
        pen = ReverseContourPen(destination) if (area.value > 0) != is_hole else destination
        commands.replay(pen)

    output = TTGlyphPen(None)
    if outlines:
        merged = pathops.simplify(outline, fix_winding=True, clockwise=True)
        merged.draw(Cu2QuPen(output, max_err=0.7))
    result = output.glyph()
    result.recalcBounds(None)
    return result


def feature_source(glyph_objects):
    groups = {
        "A": "AАÀÁÂÃÄÅ", "T": "TТ", "V": "VWYÝŸ", "U": "УЎ",
        "Roof": "ГҐ", "P": "PР", "Round": "OОQÒÓÔÕÖØСCG",
        "L": "L", "topLower": "т", "slantLower": "vwуўyýÿ",
        "roundLower": "aàáâãäåаеeèéêëoòóôõöøосcç",
        "softLower": "зэяnñmугґ",
        "period": ".,…‚„", "rightQuote": "»›’”",
        "leftQuote": "«‹‘“",
    }
    kerning = (
        ("@A", "@T", -69), ("@A", "@V", -61),
        ("@A", "@U", -47), ("@A", "@Roof", -67),
        ("@A", "@Round", -22), ("@A", "@slantLower", -25),
        ("@A", "@topLower", -25), ("@A", "@rightQuote", -48),
        ("@T", "@A", -67), ("@T", "@roundLower", -54),
        ("@T", "@softLower", -40), ("@T", "@period", -69),
        ("@T", "@Round", -22), ("@Roof", "@A", -90),
        ("@Roof", "@roundLower", -65), ("@Roof", "@softLower", -54),
        ("@Roof", "@period", -95), ("@V", "@A", -66),
        ("@V", "@roundLower", -46), ("@V", "@softLower", -29),
        ("@V", "@period", -72), ("@U", "@A", -51),
        ("@U", "@roundLower", -37), ("@U", "@softLower", -27),
        ("@U", "@period", -69), ("@P", "@A", -52),
        ("@P", "@period", -85), ("@P", "@roundLower", -13),
        ("@L", "@T", -70), ("@L", "@V", -63),
        ("@L", "@Round", -24), ("@L", "@rightQuote", -56),
        ("@Round", "@A", -23), ("@Round", "@T", -22),
        ("@Round", "@V", -22), ("@topLower", "@roundLower", -20),
        ("@topLower", "@period", -37), ("@slantLower", "@period", -43),
        ("@slantLower", "@roundLower", -17), ("@leftQuote", "@A", -42),
        ("@leftQuote", "@roundLower", -22),
        ("r", "@period", -49), ("r", "@roundLower", -12),
        ("К", "@roundLower", -19), ("к", "@roundLower", -12),
        ("F", "@A", -46), ("F", "@period", -61),
    )
    rules = ["languagesystem DFLT dflt;", "languagesystem latn dflt;",
             "languagesystem cyrl dflt;"]
    for group, chars in groups.items():
        names = " ".join(glyph_name(char) for char in chars if char in GLYPHS)
        rules.append(f"@{group} = [{names}];")
    rules.append("feature kern {")
    for left, right, value in kerning:
        left = left if left.startswith("@") else glyph_name(left)
        right = right if right.startswith("@") else glyph_name(right)
        rules.append(f"  pos {left} {right} {value};")
    rules.append("} kern;")

    marks = [char for char in GLYPHS if len(char) == 1 and category(char) == "Mn"]
    cedilla = "\N{COMBINING CEDILLA}"
    top_marks = " ".join(glyph_name(char) for char in marks if char != cedilla)
    rules.extend([
        f"@AboveMarks = [{top_marks}];",
        "feature ccmp { sub i' @AboveMarks by dotlessi; } ccmp;",
        "markClass @AboveMarks <anchor 0 0> @TOP;",
        f"markClass {glyph_name(cedilla)} <anchor 0 0> @BOTTOM;",
        "feature mark {",
    ])
    for char in GLYPHS:
        if not char.isalpha():
            continue
        name = glyph_name(char)
        outline = glyph_objects[name]
        middle = otRound((outline.xMin + outline.xMax) / 2)
        top = X_HEIGHT if char == "i" else max(X_HEIGHT, outline.yMax)
        rules.append(f"  pos base {name} <anchor {middle} {top}> mark @TOP "
                     f"<anchor {middle} {min(0, outline.yMin)}> mark @BOTTOM;")
    rules.append("} mark;")
    return "\n".join(rules)


def main():
    glyph(".notdef", 600, "M44 -14 H556 V722 H44 Z", "!M124 68 H476 V640 H124 Z")
    cmap = {ord(char): glyph_name(char) for char in GLYPHS if len(char) == 1}
    characters = [".notdef", *(chr(codepoint) for codepoint in sorted(cmap))]
    order = [".notdef", *(cmap[ord(char)] for char in characters[1:])]
    glyph_objects = {name: true_type_outline(GLYPHS[char][1])
                     for name, char in zip(order, characters)}
    horizontal_metrics = {name: (GLYPHS[char][0], getattr(glyph_objects[name], "xMin", 0))
                          for name, char in zip(order, characters)}

    font = FontBuilder(UNITS, isTTF=True)
    timestamp = int(datetime(2026, 11, 27, tzinfo=timezone.utc).timestamp()) + 2082844800
    font.updateHead(fontRevision=0.1, created=timestamp, modified=timestamp, lowestRecPPEM=10)
    font.font.recalcTimestamp = False
    font.setupGlyphOrder(order)
    font.setupCharacterMap(cmap)
    font.setupGlyf(glyph_objects)
    font.setupHorizontalMetrics(horizontal_metrics)
    font.setupHorizontalHeader(ascent=ASCENT, descent=DESCENT, lineGap=0)
    font.setupNameTable({
        "familyName": "Repet Sans Medium",
        "styleName": "Regular",
        "uniqueFontIdentifier": "Repet Sans Medium 0.100",
        "fullName": {"en": "Repet Sans Medium", "ru": "Репет Санс Medium"},
        "psName": STEM,
        "version": "Version 0.100",
        "typographicFamily": {"en": "Repet Sans", "ru": "Репет Санс"},
        "typographicSubfamily": "Medium",
        "description": "An original geometric-humanist sans serif for Repet.",
    })
    font.setupOS2(
        version=4, usWeightClass=500, usWidthClass=5, fsSelection=0xC0, fsType=0,
        sTypoAscender=ASCENT, sTypoDescender=DESCENT, sTypoLineGap=0,
        usWinAscent=ASCENT, usWinDescent=-DESCENT, sxHeight=X_HEIGHT,
        sCapHeight=CAP_HEIGHT, yStrikeoutPosition=270, yStrikeoutSize=70,
    )
    font.setupPost(underlinePosition=-96, underlineThickness=69)
    addOpenTypeFeaturesFromString(font.font, feature_source(glyph_objects))
    font.save(OUTPUT_DIR / f"{STEM}.ttf")
    font.font.flavor = "woff2"
    font.save(OUTPUT_DIR / f"{STEM}.woff2")


if __name__ == "__main__":
    main()
