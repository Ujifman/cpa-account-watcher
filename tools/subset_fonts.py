"""Regenerate the small static PNG fonts from the Google Fonts variable TTFs."""

import hashlib
from pathlib import Path
import sys

from fontTools import subset
from fontTools.ttLib import TTFont
from fontTools.varLib.instancer import instantiateVariableFont


SRC = Path(__file__).resolve().parents[1] / "src"
SOURCES = {
    "KR": "194018e6b2b293a7964f037b25c0249ce1418bc9ab3c971060a03aa57861e252",
    "SC": "a3041811a78c361b1de50f953c805e0244951c21c5bd412f7232ef0d899af0da",
    "TC": "864727d210d54f2537bbe23b3a839436c3992af72de9322af5270897246bd44f",
}


def build(directory):
    chars = set(map(ord, (SRC / "language.go").read_text(encoding="utf-8") + "…—"))
    for start, stop in ((32, 127), (0xA0, 0x180), (0x400, 0x500), (0x1EA0, 0x1EFA)):
        chars.update(range(start, stop))
    for region, digest in SOURCES.items():
        path = directory / f"NotoSans{region}[wght].ttf"
        if hashlib.sha256(path.read_bytes()).hexdigest() != digest:
            raise SystemExit(f"Unexpected font hash for {path}")
        options = subset.Options()
        options.layout_features = []
        subsetter = subset.Subsetter(options=options)
        subsetter.populate(unicodes=chars)
        font = TTFont(path, recalcTimestamp=False)
        subsetter.subset(font)
        instantiateVariableFont(font, {"wght": 500}, inplace=True)
        font.save(SRC / f"report-{region}.ttf")


if __name__ == "__main__":
    build(Path(sys.argv[1]))
