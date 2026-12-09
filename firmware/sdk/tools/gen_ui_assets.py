# /// script
# requires-python = ">=3.11"
# dependencies = ["pillow>=11", "fonttools>=4.55", "brotli>=1.1", "resvg-py>=0.1"]
# ///
"""Generates src/AtomUIAssets.cpp: the screen runtime's fonts and icons.

    uv run firmware/sdk/tools/gen_ui_assets.py

Sources, downloaded into ~/.cache/atom-ui-assets at pinned versions:
  Geist (SIL OFL 1.1), anti-aliased at 4 bits per pixel, for color screens.
  Spleen (BSD-2-Clause), 1 bit per pixel, for monochrome and tiny screens.
  Lucide (ISC), anti-aliased at 4 bits per pixel, at 16, 24 and 32 px.
"""

import io
import pathlib
import tarfile
import urllib.request

import resvg_py
from fontTools.ttLib import TTFont
from fontTools.varLib import instancer
from PIL import Image, ImageFont

ROOT = pathlib.Path(__file__).resolve().parent.parent
OUT = ROOT / "src" / "AtomUIAssets.cpp"
CACHE = pathlib.Path.home() / ".cache" / "atom-ui-assets"

GEIST_URL = "https://registry.npmjs.org/@fontsource-variable/geist/-/geist-5.2.8.tgz"
LUCIDE_URL = "https://registry.npmjs.org/lucide-static/-/lucide-static-0.468.0.tgz"
SPLEEN_URL = "https://github.com/fcambus/spleen/releases/download/2.1.0/spleen-2.1.0.tar.gz"

# Printable ASCII and the symbols sensor and assistant UIs need.
CODEPOINTS = list(range(0x20, 0x7F)) + [
    0xA3, 0xB0, 0xB1, 0xB5, 0xB7, 0xD7, 0x2013, 0x2014, 0x2019, 0x201C, 0x201D,
    0x2022, 0x2026, 0x20AC, 0x2191, 0x2193, 0x2212,
]

# (id, px, weight) — the id is the C++ name; keep in step with FontId in AtomUIAssets.h.
GEIST_SIZES = [("Sans11", 11, 500), ("Sans13", 13, 500), ("Sans16", 16, 500), ("Sans20", 20, 600),
               ("Sans26", 26, 600), ("Sans36", 36, 600), ("Sans48", 48, 600)]
# The largest size is for readings and clocks, so it carries only what numbers need; the renderer
# draws any other character from the next size down.
NUMERIC = {ord(c) for c in " +-.,:/%0123456789"} | {0xB0, 0x2212}
SPLEEN_SIZES = [("Pixel8", "5x8"), ("Pixel12", "6x12"), ("Pixel16", "8x16"), ("Pixel24", "12x24"),
                ("Pixel32", "16x32")]

# Atom name -> Lucide name. Keep names short and obvious; agents guess them.
ICONS = {
    "power": "power", "light": "lightbulb", "light-off": "lightbulb-off",
    "thermometer": "thermometer", "droplet": "droplet", "humidity": "droplets", "wind": "wind",
    "fan": "fan", "sun": "sun", "moon": "moon", "cloud": "cloud", "rain": "cloud-rain",
    "snow": "snowflake", "zap": "zap", "battery": "battery", "battery-charging": "battery-charging",
    "battery-low": "battery-low", "plug": "plug", "wifi": "wifi", "wifi-off": "wifi-off",
    "bluetooth": "bluetooth", "bell": "bell", "bell-off": "bell-off", "lock": "lock",
    "unlock": "lock-open", "home": "house", "settings": "settings",
    "sliders": "sliders-horizontal", "check": "check", "x": "x", "plus": "plus", "minus": "minus",
    "chevron-left": "chevron-left", "chevron-right": "chevron-right", "chevron-up": "chevron-up",
    "chevron-down": "chevron-down", "arrow-left": "arrow-left", "arrow-right": "arrow-right",
    "arrow-up": "arrow-up", "arrow-down": "arrow-down", "play": "play", "pause": "pause",
    "stop": "square", "next": "skip-forward", "previous": "skip-back", "volume": "volume-2",
    "mute": "volume-x", "music": "music", "mic": "mic", "timer": "timer", "clock": "clock",
    "calendar": "calendar", "alarm": "alarm-clock", "refresh": "refresh-cw", "undo": "rotate-ccw",
    "info": "info", "alert": "circle-alert", "warning": "triangle-alert", "ok": "circle-check",
    "help": "circle-help", "heart": "heart", "star": "star", "sparkles": "sparkles", "bot": "bot",
    "message": "message-circle", "send": "send", "user": "user", "gauge": "gauge",
    "activity": "activity", "door-open": "door-open", "door": "door-closed", "blinds": "blinds",
    "tv": "tv", "camera": "camera", "eye": "eye", "trash": "trash-2", "edit": "pencil",
    "search": "search", "menu": "menu", "more": "ellipsis", "flame": "flame", "leaf": "leaf",
    "plant": "sprout", "coffee": "coffee", "car": "car", "loader": "loader-circle",
    "shield": "shield", "wrench": "wrench",
}
ICON_SIZES = [16, 24, 32]


def fetch(url: str) -> pathlib.Path:
    CACHE.mkdir(parents=True, exist_ok=True)
    dest = CACHE / url.rsplit("/", 1)[-1]
    if not dest.exists():
        with urllib.request.urlopen(url) as r:
            dest.write_bytes(r.read())
    target = CACHE / (dest.name + ".d")
    if not target.exists():
        with tarfile.open(dest) as tar:
            tar.extractall(target, filter="data")
    return target


def quantize4(alpha: int) -> int:
    return min(15, (alpha + 8) >> 4)


def pack4(pixels: list[int], w: int, h: int) -> bytes:
    """Rows of 4-bit coverage, two pixels per byte (high nibble first), each row byte-aligned."""
    out = bytearray()
    for y in range(h):
        row = pixels[y * w:(y + 1) * w]
        for x in range(0, w, 2):
            a = quantize4(row[x])
            b = quantize4(row[x + 1]) if x + 1 < w else 0
            out.append((a << 4) | b)
    return bytes(out)


def pack1(bits: list[int], w: int, h: int) -> bytes:
    """Rows of 1-bit pixels, most significant bit first, each row byte-aligned."""
    out = bytearray()
    for y in range(h):
        for x in range(0, w, 8):
            byte = 0
            for i in range(8):
                if x + i < w and bits[y * w + x + i]:
                    byte |= 0x80 >> i
            out.append(byte)
    return bytes(out)


def geist_fonts():
    src = fetch(GEIST_URL) / "package" / "files" / "geist-latin-wght-normal.woff2"
    fonts = []
    for name, px, weight in GEIST_SIZES:
        tt = TTFont(src)
        tt.flavor = None
        static = instancer.instantiateVariableFont(tt, {"wght": weight})
        buf = io.BytesIO()
        static.save(buf)
        buf.seek(0)
        font = ImageFont.truetype(buf, px)
        ascent, descent = font.getmetrics()
        glyphs, bitmap = [], bytearray()
        cmap = static.getBestCmap()
        for cp in CODEPOINTS:
            if cp not in cmap or (px == 48 and cp not in NUMERIC):
                continue
            ch = chr(cp)
            advance = round(font.getlength(ch))
            mask, (ox, oy) = font.getmask2(ch, mode="L", anchor="ls")
            w, h = mask.size
            if w == 0 or h == 0:
                glyphs.append((cp, 0, 0, 0, 0, advance, len(bitmap)))
                continue
            pixels = list(mask)
            glyphs.append((cp, w, h, ox, oy, advance, len(bitmap)))
            bitmap += pack4(pixels, w, h)
        fonts.append((name, 4, ascent + descent + max(1, px // 8), ascent, glyphs, bytes(bitmap)))
    return fonts


def parse_bdf(path: pathlib.Path):
    glyphs, ascent, descent = {}, 0, 0
    lines = path.read_text(encoding="latin-1").splitlines()
    i = 0
    while i < len(lines):
        line = lines[i]
        if line.startswith("FONT_ASCENT"):
            ascent = int(line.split()[1])
        elif line.startswith("FONT_DESCENT"):
            descent = int(line.split()[1])
        elif line.startswith("STARTCHAR"):
            cp = adv = 0
            bbx = (0, 0, 0, 0)
            rows = []
            i += 1
            while not lines[i].startswith("ENDCHAR"):
                part = lines[i].split()
                if part[0] == "ENCODING":
                    cp = int(part[1])
                elif part[0] == "DWIDTH":
                    adv = int(part[1])
                elif part[0] == "BBX":
                    bbx = tuple(int(v) for v in part[1:5])
                elif part[0] == "BITMAP":
                    i += 1
                    while not lines[i].startswith("ENDCHAR"):
                        rows.append(int(lines[i], 16))
                        i += 1
                    break
                i += 1
            glyphs[cp] = (adv, bbx, rows)
        i += 1
    return ascent, descent, glyphs


def spleen_fonts():
    root = fetch(SPLEEN_URL) / "spleen-2.1.0"
    fonts = []
    for name, size in SPLEEN_SIZES:
        ascent, descent, table = parse_bdf(root / f"spleen-{size}.bdf")
        glyphs, bitmap = [], bytearray()
        for cp in CODEPOINTS:
            if cp not in table:
                continue
            adv, (w, h, xoff, yoff), rows = table[cp]
            row_bytes = (w + 7) // 8
            bits = []
            for r in rows:
                for x in range(w):
                    bits.append((r >> (row_bytes * 8 - 1 - x)) & 1)
            # BDF y offset is from the baseline to the bitmap's bottom; ours is to its top.
            top = -(yoff + h)
            glyphs.append((cp, w, h, xoff, top, adv, len(bitmap)))
            bitmap += pack1(bits, w, h)
        fonts.append((name, 1, ascent + descent, ascent, glyphs, bytes(bitmap)))
    return fonts


def icons():
    root = fetch(LUCIDE_URL) / "package" / "icons"
    entries = []
    for name, lucide in ICONS.items():
        svg = (root / f"{lucide}.svg").read_text().replace("currentColor", "#ffffff")
        sizes = []
        for px in ICON_SIZES:
            png = resvg_py.svg_to_bytes(svg_string=svg, width=px, height=px)
            img = Image.open(io.BytesIO(bytes(png))).convert("RGBA")
            alpha = list(img.getchannel("A").tobytes())
            sizes.append(pack4(alpha, px, px))
        entries.append((name, sizes))
    return entries


def c_bytes(data: bytes) -> str:
    lines = []
    for i in range(0, len(data), 24):
        lines.append("    " + ", ".join(f"0x{b:02x}" for b in data[i:i + 24]) + ",")
    return "\n".join(lines) or "    0,"


def main():
    fonts = geist_fonts() + spleen_fonts()
    icon_set = icons()

    out = [
        "// Generated by tools/gen_ui_assets.py; do not edit.",
        "// Geist: SIL Open Font License 1.1, Copyright 2024 The Geist Project Authors.",
        "// Spleen: BSD-2-Clause, Copyright (c) 2018-2024 Frederic Cambus.",
        "// Lucide icons: ISC License, Copyright (c) Lucide Contributors 2022; portions Copyright (c)",
        "// Cole Bemis 2013-2022 as part of Feather (MIT).",
        "",
        '#include "AtomUIAssets.h"',
        "",
        "namespace atom {",
        "namespace ui {",
        "",
    ]
    total = 0
    for name, bpp, line_height, ascent, glyphs, bitmap in fonts:
        total += len(bitmap) + len(glyphs) * 12
        out.append(f"static const uint8_t k{name}Bitmap[] ATOM_UI_PROGMEM = {{\n{c_bytes(bitmap)}\n}};")
        out.append(f"static const Glyph k{name}Glyphs[] ATOM_UI_PROGMEM = {{")
        for cp, w, h, x, y, adv, off in glyphs:
            out.append(f"    {{0x{cp:04x}, {w}, {h}, {x}, {y}, {adv}, {off}}},")
        out.append("};")
        out.append(
            f"static const Font k{name} = {{k{name}Bitmap, k{name}Glyphs, {len(glyphs)}, "
            f"{line_height}, {ascent}, {bpp}}};"
        )
        out.append("")
    out.append("const Font* const kFonts[kFontCount] = {")
    out.append("    " + ", ".join(f"&k{f[0]}" for f in fonts) + ",")
    out.append("};")
    out.append("")

    names = "".join(name + "\\0" for name, _ in icon_set)
    out.append(f'const char kIconNames[] ATOM_UI_PROGMEM = "{names}";')
    data, offsets = bytearray(), []
    for _, sizes in icon_set:
        row = []
        for blob in sizes:
            row.append(len(data))
            data += blob
        offsets.append(row)
    total += len(data)
    out.append(f"const uint8_t kIconBitmap[] ATOM_UI_PROGMEM = {{\n{c_bytes(bytes(data))}\n}};")
    out.append(f"const uint32_t kIconOffsets[kIconCount][kIconSizeCount] ATOM_UI_PROGMEM = {{")
    for row in offsets:
        out.append("    {" + ", ".join(str(v) for v in row) + "},")
    out.append("};")
    out.append("")
    out.append("}  // namespace ui")
    out.append("}  // namespace atom")
    OUT.write_text("\n".join(out) + "\n")

    header = ROOT / "src" / "AtomUIAssets.h"
    text = header.read_text()
    for marker, value in (("kFontCount", len(fonts)), ("kIconCount", len(icon_set))):
        start = text.index(f"constexpr uint16_t {marker} = ")
        end = text.index(";", start)
        text = text[:start] + f"constexpr uint16_t {marker} = {value}" + text[end:]
    header.write_text(text)
    names_go = ROOT.parent.parent / "uipreview" / "icons_gen.go"
    names_go.write_text(
        "// Code generated by firmware/sdk/tools/gen_ui_assets.py; DO NOT EDIT.\n\n"
        "package uipreview\n\n// Icons the screen runtime draws, by name.\nvar Icons = []string{\n"
        + "".join(f'\t"{name}",\n' for name, _ in icon_set) + "}\n"
    )
    print(f"{OUT.relative_to(ROOT.parent.parent)}: {len(fonts)} fonts, {len(icon_set)} icons, "
          f"{total // 1024} KB of glyph and icon data")


if __name__ == "__main__":
    main()
