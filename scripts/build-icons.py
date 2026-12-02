#!/usr/bin/env python3
"""Regenerate gcrun icon assets from their geometric definitions.

Small sizes (16/32) use the solid-fill mark, which stays legible in the Chrome
toolbar and in store search results. Large sizes (48/128) use the split-ring
mark, where the ring shows traffic allocation: mint for live, amber for canary.

Requires: rsvg-convert, Pillow.  Run from the repo root:  python3 scripts/build-icons.py
"""
import math, os, subprocess, sys

AMBER = "#F2A33C"; MINT = "#3DDC97"; LIGHT = "#E8F0FF"; INK = "#0B1220"
ROUND = 'stroke-linecap="round" stroke-linejoin="round"'
ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))


def _pt(cx, cy, r, deg):
    t = math.radians(deg)
    return cx + r * math.cos(t), cy + r * math.sin(t)


def _arc(cx, cy, r, a1, a2):
    x1, y1 = _pt(cx, cy, r, a1)
    x2, y2 = _pt(cx, cy, r, a2)
    large = 1 if (a2 - a1) % 360 > 180 else 0
    return f"M{x1:.2f} {y1:.2f} A {r} {r} 0 {large} 1 {x2:.2f} {y2:.2f}"


def split_ring(r=60, w=8, amber_deg=90, gap=9):
    end = -90 + (360 - amber_deg - 2 * gap)
    return (f'<g fill="none" stroke-linecap="round">'
            f'<path d="{_arc(64,64,r,-90,end)}" stroke="{MINT}" stroke-width="{w}"/>'
            f'<path d="{_arc(64,64,r,end+gap,end+gap+amber_deg)}" stroke="{AMBER}" stroke-width="{w}"/></g>')


def chevron(scale=0.92, upper=AMBER, lower=MINT, cursor=LIGHT):
    return (f'<g fill="none" {ROUND}>'
            f'<path d="M44 42 L70 64" stroke="{upper}" stroke-width="{11*scale:.2f}"/>'
            f'<path d="M44 86 L70 64" stroke="{lower}" stroke-width="{13*scale:.2f}"/></g>'
            f'<rect x="82" y="52" width="{16*scale:.2f}" height="{24*scale:.2f}" rx="4" fill="{cursor}"/>')


def _svg(body):
    return ('<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 128 128" '
            f'width="128" height="128" role="img" aria-label="gcrun">{body}</svg>')


def icon_large():
    return _svg(f'<circle cx="64" cy="64" r="64" fill="{INK}"/>' + split_ring() + chevron())


def icon_small():
    return _svg(f'<circle cx="64" cy="64" r="64" fill="{MINT}"/>'
                f'<g fill="none" {ROUND}>'
                f'<path d="M40 40 L68 64" stroke="{INK}" stroke-width="13"/>'
                f'<path d="M40 88 L68 64" stroke="{INK}" stroke-width="15"/></g>'
                f'<rect x="80" y="50" width="18" height="28" rx="4.5" fill="{INK}"/>')


def mark(on_dark: bool):
    """Ring + chevron with no disc, for inline use on a page background."""
    return _svg(split_ring() + chevron(cursor=LIGHT if on_dark else INK))


FILES = {
    "assets/gcrun-icon.svg": icon_large(),
    "assets/gcrun-icon-small.svg": icon_small(),
    "assets/gcrun-mark-dark.svg": mark(on_dark=True),
    "assets/gcrun-mark.svg": mark(on_dark=False),
}
# size -> source svg
RASTER = {16: "assets/gcrun-icon-small.svg", 32: "assets/gcrun-icon-small.svg",
          48: "assets/gcrun-icon.svg", 128: "assets/gcrun-icon.svg"}


def main():
    os.chdir(ROOT)
    os.makedirs("assets", exist_ok=True)
    for path, body in FILES.items():
        with open(path, "w") as fh:
            fh.write(body + "\n")
        print("wrote", path)
    for size, src in RASTER.items():
        out = f"assets/icon{size}.png"
        subprocess.run(["rsvg-convert", "-w", str(size), "-h", str(size), src, "-o", out], check=True)
        print(f"rendered icon{size}.png  <- {src}")


if __name__ == "__main__":
    sys.exit(main())
