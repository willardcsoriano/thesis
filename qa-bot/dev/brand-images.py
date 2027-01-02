"""Draws the link-preview image and the icons.

Run through `npm run brand -- --images`, which passes the name and the thesis
title from src/brand.ts and the folder to write into. The preview image
carries both, so it is redrawn after either changes. The icons carry a
question mark and no name, so a rename leaves them as they are.

Needs Pillow and the DejaVu Sans fonts (Debian: python3-pil, fonts-dejavu-core).
The fonts are found through fontconfig and the run stops if another family
comes back, since a fallback face would change the picture without saying so.
"""

import subprocess
import sys

from PIL import Image, ImageDraw, ImageFont

PAPER = "#ffffff"
INK = "#1f2328"
MUTED = "#59636e"
RULE = "#d1d9e0"
ACCENT = "#0550ae"


def font_file(style: str) -> str:
    found = subprocess.run(
        ["fc-match", "-f", "%{family}|%{file}", f"DejaVu Sans:style={style}"],
        check=True, capture_output=True, text=True,
    ).stdout
    family, _, path = found.partition("|")
    if family != "DejaVu Sans" or not path:
        sys.exit(f"brand-images: DejaVu Sans {style} is not installed (fontconfig gave {found!r})")
    return path


def wrap(draw: ImageDraw.ImageDraw, text: str, font: ImageFont.FreeTypeFont, width: int) -> list[str]:
    lines: list[str] = []
    line = ""
    for word in text.split():
        trial = f"{line} {word}".strip()
        if line and draw.textlength(trial, font=font) > width:
            lines.append(line)
            line = word
        else:
            line = trial
    return [*lines, line] if line else lines


def preview(name: str, title: str, out: str) -> None:
    """1200 x 630, the size link previews ask for: the name, then the thesis."""
    width, height, margin = 1200, 630, 96
    image = Image.new("RGB", (width, height), PAPER)
    draw = ImageDraw.Draw(image)
    draw.rectangle([0, 0, 15, height], fill=ACCENT)
    # The name is set as large as fits on one line, and the run stops when
    # that is too small to read in a preview.
    size = 92
    bold = ImageFont.truetype(font_file("Bold"), size)
    while draw.textlength(name, font=bold) > width - 2 * margin:
        size -= 2
        if size < 48:
            sys.exit("brand-images: the name does not fit the preview image on one line")
        bold = ImageFont.truetype(font_file("Bold"), size)
    regular = ImageFont.truetype(font_file("Book"), 46)
    small = ImageFont.truetype(font_file("Book"), 30)
    title_lines = wrap(draw, title, regular, width - 2 * margin)
    if len(title_lines) > 4:
        sys.exit("brand-images: the thesis title does not fit the preview image in four lines")
    y = 132
    draw.text((margin, y), name, font=bold, fill=INK)
    y += 150
    draw.line([margin, y, width - margin, y], fill=RULE, width=2)
    y += 36
    for line in title_lines:
        draw.text((margin, y), line, font=regular, fill=INK)
        y += 64
    draw.text((margin, height - 104), "Questions answered from the thesis, with sources", font=small, fill=MUTED)
    image.save(f"{out}/og-image.png", optimize=True)


def icon(size: int, rounded: bool) -> Image.Image:
    """A white question mark on the accent colour, drawn large and scaled down."""
    scale = 4
    side = size * scale
    image = Image.new("RGBA", (side, side), (0, 0, 0, 0))
    draw = ImageDraw.Draw(image)
    if rounded:
        draw.rounded_rectangle([0, 0, side - 1, side - 1], radius=side * 0.2, fill=ACCENT)
    else:
        draw.rectangle([0, 0, side, side], fill=ACCENT)
    font = ImageFont.truetype(font_file("Bold"), int(side * 0.66))
    left, top, right, bottom = draw.textbbox((0, 0), "?", font=font)
    draw.text(((side - (right - left)) / 2 - left, (side - (bottom - top)) / 2 - top), "?", font=font, fill="#ffffff")
    return image.resize((size, size), Image.LANCZOS)


def main() -> None:
    if len(sys.argv) != 4:
        sys.exit("usage: brand-images.py NAME THESIS_TITLE OUTPUT_FOLDER")
    name, title, out = sys.argv[1:]
    preview(name, title, out)
    icon(192, rounded=True).save(f"{out}/icon-192.png", optimize=True)
    icon(512, rounded=True).save(f"{out}/icon-512.png", optimize=True)
    # iOS rounds the corners itself and shows black behind any transparency.
    icon(180, rounded=False).convert("RGB").save(f"{out}/apple-touch-icon.png", optimize=True)
    icon(48, rounded=True).save(f"{out}/favicon.ico", sizes=[(16, 16), (32, 32), (48, 48)])
    print("drawn  og-image.png, icon-192.png, icon-512.png, apple-touch-icon.png, favicon.ico")


if __name__ == "__main__":
    main()
