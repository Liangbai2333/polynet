#!/usr/bin/env python3
"""Generate the app icon and the menu bar icons.

The shapes are defined here; every other file in this directory is output.

    python3 assets/icon/generate.py

Needs rsvg-convert (librsvg) and, for AppIcon.icns, macOS's iconutil.

The dots in the letter are networks: the menu bar shows one dot per connected
network, up to five, and a badge when a network has a problem. Menu bar icons
are single-color templates in an 18 pt box.
"""

import math
import struct
import subprocess
import tempfile
from pathlib import Path

OUT = Path(__file__).resolve().parent

YELLOW = "#F0C258"
CREAM = "#FFF8E8"
INK = "#1E1C1B"


def letter(cx, cy, radius, ring, stem, fillet, bottom, corner):
    """Path of the P: a ring, a stem, and an arc tangent to both."""
    left = cx - radius
    right = left + stem
    dx = right + fillet - cx
    reach = radius + fillet
    fy = cy + math.sqrt(reach**2 - dx**2)
    px, py = cx + radius * dx / reach, cy + radius * (fy - cy) / reach
    return (
        f"M{left} {cy}A{radius} {radius} 0 1 1 {px:.3f} {py:.3f}"
        f"A{fillet} {fillet} 0 0 0 {right} {fy:.3f}V{bottom - corner}"
        f"A{corner} {corner} 0 0 1 {right - corner} {bottom}H{left + corner}"
        f"A{corner} {corner} 0 0 1 {left} {bottom - corner}Z"
        + circle_path(cx, cy, radius - ring)
    )


def circle_path(cx, cy, r):
    return f"M{cx - r} {cy}A{r} {r} 0 1 0 {cx + r} {cy}A{r} {r} 0 1 0 {cx - r} {cy}Z"


def dots(points, r, color):
    return "".join(
        f'<circle cx="{x:g}" cy="{y:g}" r="{r}" fill="{color}"/>' for x, y in points
    )


def gradient(name, x1, y1, x2, y2, start, end):
    return (
        f'<linearGradient id="{name}" gradientUnits="userSpaceOnUse" '
        f'x1="{x1}" y1="{y1}" x2="{x2}" y2="{y2}">'
        f'<stop offset="0" stop-color="{start}"/><stop offset="1" stop-color="{end}"/>'
        "</linearGradient>"
    )


def svg(box, body, size=""):
    return (
        f'<svg xmlns="http://www.w3.org/2000/svg"{size} viewBox="0 0 {box} {box}">'
        f"{body}</svg>\n"
    )


def app_icon():
    cx, cy, radius, ring, dot = 518, 434, 232, 70, 36
    # The gaps between the dots equal the gaps between the dots and the ring.
    spread = (radius - ring + dot) / (1 + 2 * math.sin(math.pi / 3))
    points = [
        (
            round(cx + spread * math.cos(math.radians(a)), 1),
            round(cy + spread * math.sin(math.radians(a)), 1),
        )
        for a in (-90, 30, 150)
    ]
    return svg(
        1024,
        "<defs>"
        + gradient("tile", 0, 100, 0, 924, "#F3C75F", "#EDBC50")
        + gradient("ring", 300, 190, 740, 650, "#2B2826", INK)
        + gradient("hole", 0, 260, 0, 580, CREAM, "#FCF1D8")
        + "</defs>"
        '<rect x="100" y="100" width="824" height="824" rx="186" fill="url(#tile)"/>'
        f'<circle cx="{cx}" cy="{cy}" r="{radius - 20}" fill="url(#hole)"/>'
        f'<path fill-rule="evenodd" fill="{INK}" '
        f'd="{letter(cx, cy, radius, ring, 92, 90, 822, 8)}"/>'
        '<path fill-rule="evenodd" fill="url(#ring)" '
        f'd="{circle_path(cx, cy, radius)}{circle_path(cx, cy, radius - ring)}"/>'
        + dots(points, dot, "#1F1D1B")
        + '<rect x="102" y="102" width="820" height="820" rx="184" fill="none" '
        'stroke="#000" stroke-opacity=".1" stroke-width="4"/>',
    )


def small_app_icon(points):
    """The app icon for 16 and 32 px, drawn on a grid of 16 pixels."""
    return svg(
        16,
        f'<rect x="1" y="1" width="14" height="14" rx="3.2" fill="{YELLOW}"/>'
        f'<circle cx="8" cy="7" r="4.4" fill="{CREAM}"/>'
        f'<path fill-rule="evenodd" fill="{INK}" '
        f'd="{letter(8, 7, 5, 1.2, 2, 1.6, 14, 0.2)}"/>' + dots(points, 1, INK),
    )


# Dot positions from the center of the hole, and the dot radius.
MENU_BAR_DOTS = [
    ([], 0),
    ([(0, 0)], 2),
    ([(-1.75, 1.75), (1.75, -1.75)], 1.55),
    ([(0, -2.1), (-2, 1.4), (2, 1.4)], 1.45),
    ([(-1.75, -1.75), (1.75, -1.75), (-1.75, 1.75), (1.75, 1.75)], 1.25),
    ([(-2.15, -2.15), (2.15, -2.15), (0, 0), (-2.15, 2.15), (2.15, 2.15)], 1.1),
]


def menu_bar_icon(connected, error):
    cx, cy = 9, 7.5
    points, r = MENU_BAR_DOTS[connected]
    body = (
        f'<path fill-rule="evenodd" d="{letter(cx, cy, 6.5, 1.4, 2, 2.2, 17, 0.2)}"/>'
        + dots([(cx + x, cy + y) for x, y in points], r, "#000")
    )
    if connected == 0:
        body = f'<g opacity=".4">{body}</g>'
    if error:
        # The lower right dot of five sits closer to the badge than the others.
        gap = 4.1 if connected == 5 else 4.5
        # Clipped and not masked: macOS draws the masks of an SVG blurred.
        body = (
            '<clipPath id="gap"><path clip-rule="evenodd" '
            f'd="M0 0H18V18H0Z{circle_path(14, 14, gap)}"/></clipPath>'
            f'<g clip-path="url(#gap)">{body}</g>'
            f'<path fill-rule="evenodd" d="{circle_path(14, 14, 3.6)}'
            "M13.4 11.8A0.6 0.6 0 0 1 14.6 11.8V14.3A0.6 0.6 0 0 1 13.4 14.3Z"
            f'{circle_path(14, 16.1, 0.7)}"/>'
        )
    return svg(18, body, ' width="18" height="18"')


def render(px, target):
    source = {16: "app-16.svg", 32: "app-32.svg"}.get(px, "app.svg")
    subprocess.run(
        ["rsvg-convert", "-w", str(px), OUT / source, "-o", target], check=True
    )


def write_icns(work):
    iconset = work / "AppIcon.iconset"
    iconset.mkdir()
    for size in (16, 32, 128, 256, 512):
        render(size, iconset / f"icon_{size}x{size}.png")
        render(size * 2, iconset / f"icon_{size}x{size}@2x.png")
    subprocess.run(
        ["iconutil", "-c", "icns", iconset, "-o", OUT / "AppIcon.icns"], check=True
    )


def write_ico(work):
    images = []
    for size in (16, 32, 48, 64, 128, 256):
        render(size, work / "image.png")
        images.append((size, (work / "image.png").read_bytes()))
    header = struct.pack("<HHH", 0, 1, len(images))
    offset = len(header) + 16 * len(images)
    data = b""
    for size, png in images:
        # A size of 0 means 256.
        header += struct.pack(
            "<BBBBHHII",
            size % 256, size % 256, 0, 0, 1, 32, len(png), offset + len(data),
        )  # fmt: skip
        data += png
    (OUT / "AppIcon.ico").write_bytes(header + data)


def main():
    (OUT / "app.svg").write_text(app_icon())
    (OUT / "app-16.svg").write_text(small_app_icon([(8, 5), (6, 8), (10, 8)]))
    (OUT / "app-32.svg").write_text(small_app_icon([(8, 5.25), (6.5, 7.9), (9.5, 7.9)]))

    menu_bar = OUT / "menubar"
    menu_bar.mkdir(exist_ok=True)
    for n in range(len(MENU_BAR_DOTS)):
        (menu_bar / f"{n}.svg").write_text(menu_bar_icon(n, error=False))
        (menu_bar / f"{n}-error.svg").write_text(menu_bar_icon(n, error=True))

    with tempfile.TemporaryDirectory() as tmp:
        write_icns(Path(tmp))
        write_ico(Path(tmp))


if __name__ == "__main__":
    main()
