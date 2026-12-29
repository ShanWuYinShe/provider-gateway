#!/usr/bin/env python3
"""Regenerate appicon.png and Windows icon.ico from the canonical BrandMark geometry.

Geometry source of truth: desktop/build/brandmark.svg (and BrandMark.svelte).
Requires Python 3 + Pillow (no third-party runtime dependencies for the app).
"""
from __future__ import annotations

import math
from pathlib import Path

from PIL import Image, ImageDraw

ROOT = Path(__file__).resolve().parent.parent
APP_ICON_PATH = ROOT / "desktop" / "build" / "appicon.png"
WIN_ICO_PATH = ROOT / "desktop" / "build" / "windows" / "icon.ico"

# Canonical BrandMark paths in a 24x24 viewBox:
#   M4.4 6.1 H8.2 C11.7 6.1 11 12 14.3 12 H19.6
#   M4.4 17.9 H8.2 C11.7 17.9 11 12 14.3 12 H19.6
#   dots at (4.4, 6.1), (4.4, 17.9), (19.6, 12) with radius 2.1


def cubic_point(p0, p1, p2, p3, t: float):
    mt = 1.0 - t
    x = mt**3 * p0[0] + 3 * mt**2 * t * p1[0] + 3 * mt * t**2 * p2[0] + t**3 * p3[0]
    y = mt**3 * p0[1] + 3 * mt**2 * t * p1[1] + 3 * mt * t**2 * p2[1] + t**3 * p3[1]
    return x, y


def build_branch(y_start: float, scale: float, offset: tuple[float, float], samples: int = 64):
    ox, oy = offset
    # Line from (4.4, y_start) to (8.2, y_start)
    p0 = (4.4, y_start)
    p1 = (8.2, y_start)
    points = []
    for i in range(9):
        t = i / 8.0
        x = p0[0] + (p1[0] - p0[0]) * t
        points.append(((x * scale) + ox, (y_start * scale) + oy))
    # Cubic from (8.2, y_start) C(11.7, y_start) (11, 12) (14.3, 12)
    c0, c1, c2, c3 = (8.2, y_start), (11.7, y_start), (11.0, 12.0), (14.3, 12.0)
    for i in range(1, samples + 1):
        x, y = cubic_point(c0, c1, c2, c3, i / samples)
        points.append(((x * scale) + ox, (y * scale) + oy))
    # Line from (14.3, 12) to (19.6, 12)
    for i in range(1, 9):
        x = 14.3 + (19.6 - 14.3) * (i / 8.0)
        points.append(((x * scale) + ox, (12.0 * scale) + oy))
    return points


def render_app_icon(size: int = 1024, supersample: int = 4) -> Image.Image:
    canvas = size * supersample

    # Background rounded rectangle with a very subtle deep-jade vertical gradient.
    top_rgb = (31, 112, 99)
    bottom_rgb = (25, 95, 84)
    gradient = Image.new("RGB", (1, canvas))
    grad_px = gradient.load()
    for y in range(canvas):
        t = y / max(1, canvas - 1)
        grad_px[0, y] = tuple(round(top_rgb[i] + (bottom_rgb[i] - top_rgb[i]) * t) for i in range(3))
    gradient = gradient.resize((canvas, canvas))

    # Soft corner radius proportional to macOS icon squircle radius.
    mask = Image.new("L", (canvas, canvas), 0)
    mdraw = ImageDraw.Draw(mask)
    radius = round(canvas * (225.0 / 1024.0))
    mdraw.rounded_rectangle([0, 0, canvas - 1, canvas - 1], radius=radius, fill=255)

    bg = Image.new("RGBA", (canvas, canvas), (0, 0, 0, 0))
    bg.paste(gradient, (0, 0), mask)

    # Overlay the canonical mark centered at (12, 12) in viewBox units.
    stroke_units = 2.0
    # Visual bounding width including dot radii: (19.6 - 4.4) + 2*2.1 = 19.4 units.
    # Fit to ~62% of canvas width for generous, balanced icon breathing room.
    scale = (canvas * 0.62) / 19.4
    offset = (canvas / 2.0 - 12.0 * scale, canvas / 2.0 - 12.0 * scale)
    stroke_px = max(1, round(stroke_units * scale))
    dot_px = round(2.1 * scale)

    art = Image.new("RGBA", (canvas, canvas), (0, 0, 0, 0))
    draw = ImageDraw.Draw(art)
    white = (255, 255, 255, 255)

    cap_r = stroke_px / 2.0
    for y_start in (6.1, 17.9):
        pts = build_branch(y_start, scale, offset)
        draw.line(pts, fill=white, width=stroke_px)
        # Paint a disc at each sample point so joins and round caps are seamless.
        for cx, cy in pts:
            draw.ellipse([cx - cap_r, cy - cap_r, cx + cap_r, cy + cap_r], fill=white)

    for cx, cy in ((4.4, 6.1), (4.4, 17.9), (19.6, 12.0)):
        px = cx * scale + offset[0]
        py = cy * scale + offset[1]
        draw.ellipse([px - dot_px, py - dot_px, px + dot_px, py + dot_px], fill=white)

    composed = Image.alpha_composite(bg, art)
    # Round outer corners again after compositing to keep antialiased outer edge clean.
    final = Image.new("RGBA", (canvas, canvas), (0, 0, 0, 0))
    final.paste(composed, (0, 0), mask)
    return final.resize((size, size), Image.Resampling.LANCZOS)


def main():
    APP_ICON_PATH.parent.mkdir(parents=True, exist_ok=True)
    WIN_ICO_PATH.parent.mkdir(parents=True, exist_ok=True)
    icon = render_app_icon()
    icon.save(APP_ICON_PATH, format="PNG")
    icon.save(
        WIN_ICO_PATH,
        format="ICO",
        sizes=[(16, 16), (32, 32), (48, 48), (64, 64), (128, 128), (256, 256)],
    )
    print(f"wrote {APP_ICON_PATH}")
    print(f"wrote {WIN_ICO_PATH}")


if __name__ == "__main__":
    main()
