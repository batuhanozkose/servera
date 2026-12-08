#!/usr/bin/env python3
"""Draws the Servera mark and writes every file made from it.

The mark is a circle split in two by a road shaped like an S (docs/brand.md). Nothing in it is drawn
by hand; it all follows from a few numbers below.

The road's centre line is laid the way railways and highways lay a curve: its curvature grows from
nothing at the centre (where the S changes hand), peaks a third of the way out and falls to nothing
again, so the road never jerks and leaves the circle straight. The lower bowl is the upper bowl
turned half a circle. The road is narrow where it goes (upper right) and wide where you stand
(lower left), with a smoothstep between the two, so its width has no corner either.

Each half of the circle is one filled path: the road's edge inside the circle as cubic Béziers, closed
by the circle's own arc. No masks or clipping, so it is the same in a browser, a design tool and a
favicon.

Needs Python 3 and numpy. Run from the repository root:

    python3 brand/source/mark.py && brand/source/rasterize.sh
"""
import math
from pathlib import Path

import numpy as np

ROOT = Path(__file__).resolve().parents[2]

# The mark's geometry, in a 32-unit box.
BOX, R = 32.0, 12.4
O = np.array([BOX / 2, BOX / 2])
TURN = 120.0        # how far the road turns in each bowl, degrees
PEAK = 0.3          # where the bend is tightest: 0 at the centre, 1 at the edge
SHARP = 4.0         # how concentrated the bend is around that point
ENTRY = 55.0        # where the road leaves the circle at the upper right, degrees from east
W_FAR, W_NEAR = 1.7, 6.2   # the road's width at its two ends

INK, PAPER = "#0a0a0b", "#f5f5f7"


def centreline(n=600):
    """The road's centre line from the upper right, through the centre, to the lower left."""
    s = np.linspace(0, 1, n)
    a, b = 1 + SHARP * PEAK, 1 + SHARP * (1 - PEAK)
    k = s ** (a - 1) * (1 - s) ** (b - 1)                       # curvature: zero at both ends
    theta = np.r_[0, np.cumsum((k[1:] + k[:-1]) / 2)]
    theta *= -math.radians(TURN) / theta[-1]                    # turning clockwise, outward
    xy = np.c_[np.r_[0, np.cumsum((np.cos(theta[1:]) + np.cos(theta[:-1])) / 2)],
               np.r_[0, np.cumsum((np.sin(theta[1:]) + np.sin(theta[:-1])) / 2)]] / (n - 1)
    end = xy[-1]
    rot = math.radians(ENTRY) - math.atan2(end[1], end[0])
    c, si = math.cos(rot), math.sin(rot)
    xy = (xy @ np.array([[c, si], [-si, c]])) * (R / np.hypot(*end))   # its end onto the circle
    half = O + np.c_[xy[:, 0], -xy[:, 1]]                        # y down
    return np.vstack([half[::-1], (2 * O - half)[1:]])          # the other half: turned 180°


def edges(pts, run_on=24.0, extra=200):
    """The road's two edges, run straight on past both ends so each leaves the circle at full width."""
    d = np.gradient(pts, axis=0)
    tang = d / np.hypot(*d.T)[:, None]
    norm = np.c_[-tang[:, 1], tang[:, 0]]
    seg = np.r_[0, np.cumsum(np.hypot(*np.diff(pts, axis=0).T))]
    t = seg / seg[-1]
    w = W_FAR + (W_NEAR - W_FAR) * t * t * (3 - 2 * t)
    k = np.linspace(1, 0, extra, endpoint=False)[:, None]
    pts = np.vstack([pts[0] - tang[0] * run_on * k, pts, pts[-1] + tang[-1] * run_on * k[::-1]])
    norm = np.vstack([np.repeat(norm[:1], extra, 0), norm, np.repeat(norm[-1:], extra, 0)])
    w = np.r_[np.full(extra, w[0]), w, np.full(extra, w[-1])]
    return pts + norm * w[:, None] / 2, pts - norm * w[:, None] / 2


def crossing(a, b):
    """Where segment ab crosses the circle, exactly on it."""
    ra, rb = np.hypot(*(a - O)), np.hypot(*(b - O))
    q = a + (b - a) * (R - ra) / (rb - ra)
    v = q - O
    return O + v / np.hypot(*v) * R


def inside(line):
    r = np.hypot(*(line - O).T)
    idx = np.nonzero(r < R)[0]
    i0, i1 = idx[0], idx[-1]
    return np.vstack([crossing(line[i0 - 1], line[i0]), line[i0:i1 + 1], crossing(line[i1 + 1], line[i1])])


def f(x):
    return f"{x:.2f}".rstrip("0").rstrip(".")


def bezier(q, every=40, move=True):
    """Cubic Béziers (Catmull-Rom) through every `every`-th point, both ends exact."""
    keep = list(q[::every])
    if not np.allclose(keep[-1], q[-1]):
        keep.append(q[-1])
    q = np.array(keep)
    out = [f"M{f(q[0][0])} {f(q[0][1])}"] if move else []
    for i in range(len(q) - 1):
        a = q[i - 1] if i else q[i]
        b, c = q[i], q[i + 1]
        d = q[i + 2] if i + 2 < len(q) else q[i + 1]
        c1, c2 = b + (c - a) / 6, c - (d - b) / 6
        out.append(f"C{f(c1[0])} {f(c1[1])} {f(c2[0])} {f(c2[1])} {f(c[0])} {f(c[1])}")
    return "".join(out)


def half(edge, other):
    """One half of the circle: this edge of the road, closed by the arc on its own side."""
    run = inside(edge)
    start, end = run[0], run[-1]
    a0 = math.atan2(start[1] - O[1], start[0] - O[0])
    a1 = math.atan2(end[1] - O[1], end[0] - O[0])
    best = None
    for sweep in (0, 1):
        span = (a0 - a1) % (2 * math.pi) if sweep else (a1 - a0) % (2 * math.pi)
        mid = a1 + (span / 2 if sweep else -span / 2)
        m = O + R * np.array([math.cos(mid), math.sin(mid)])
        score = np.min(np.hypot(*(other - m).T)) - np.min(np.hypot(*(edge - m).T))
        if best is None or score > best[0]:
            best = (score, sweep, 1 if span > math.pi else 0)
    _, sweep, large = best
    return f"{bezier(run)}A{f(R)} {f(R)} 0 {large} {sweep} {f(start[0])} {f(start[1])}Z"


def geometry():
    pts = centreline()
    left, right = edges(pts)
    halves = [half(left, right), half(right, left)]
    # For the animation: the road itself (a little wider than drawn, so it covers the halves'
    # anti-aliased edges, and run on far enough to reach the circle where it meets it at an angle),
    # and its centre line from the near end to the far end.
    l2, r2 = edges(pts, run_on=5.0, extra=60)
    widen = lambda e, o: e + (e - o) / np.hypot(*(e - o).T)[:, None] * 0.15
    road = bezier(widen(l2, r2), every=20) + "L" + bezier(widen(r2, l2)[::-1], every=20)[1:] + "Z"
    run = np.vstack([pts[0] - (pts[1] - pts[0]) / np.hypot(*(pts[1] - pts[0])) * 1.5, pts,
                     pts[-1] + (pts[-1] - pts[-2]) / np.hypot(*(pts[-1] - pts[-2])) * 3.2])
    centre = bezier(run[::-1], every=20)
    return halves, road, centre


def svg(paths, view=f"0 0 {f(BOX)} {f(BOX)}", fill=INK, extra=""):
    body = "".join(f'<path d="{p}"/>' for p in paths)
    return (f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="{view}" fill="{fill}">'
            f'{extra}{body}</svg>\n')


def app_icon(halves, size=1024):
    """Full bleed (the platform rounds the corners), the mark at 60% of the side."""
    scale = size * 0.6 / (2 * R)
    off = size / 2 - O[0] * scale
    body = "".join(f'<path d="{p}"/>' for p in halves)
    return (f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {size} {size}">'
            f'<defs><linearGradient id="g" x1="0" y1="0" x2="0" y2="1">'
            f'<stop offset="0" stop-color="#1d1d21"/><stop offset="1" stop-color="{INK}"/></linearGradient></defs>'
            f'<rect width="{size}" height="{size}" fill="url(#g)"/>'
            f'<g fill="{PAPER}" transform="translate({f(off)} {f(off)}) scale({scale:.4f})">{body}</g></svg>\n')


def main():
    halves, road, centre = geometry()
    brand = ROOT / "brand"
    (brand / "servera-mark.svg").write_text(svg(halves))
    (brand / "servera-mark-white.svg").write_text(svg(halves, fill="#ffffff"))
    (brand / "servera-icon.svg").write_text(app_icon(halves))
    # The favicon follows the system's light or dark appearance, and is cropped to the circle.
    tight = f"{f(O[0] - R - .2)} {f(O[1] - R - .2)} {f(2 * R + .4)} {f(2 * R + .4)}"
    style = f"<style>svg{{fill:{INK}}}@media (prefers-color-scheme:dark){{svg{{fill:{PAPER}}}}}</style>"
    (ROOT / "web/public/favicon.svg").write_text(svg(halves, view=tight, fill=INK, extra=style))
    q = lambda s: f"'{s}'"
    ts = ("// Generated by brand/source/mark.py: do not edit by hand.\n\n"
          "/** The Servera mark's two halves, in a 32-unit box with the circle's radius 12.4 at its centre. */\n"
          f"export const MARK_HALVES = [\n  {q(halves[0])},\n  {q(halves[1])},\n] as const\n\n"
          "/** The road between the halves, a little wider than drawn: the animation covers it, then opens it. */\n"
          f"export const MARK_ROAD =\n  {q(road)}\n\n"
          "/** The road's centre line from where you stand (lower left) to where it goes (upper right). */\n"
          f"export const MARK_CENTRE =\n  {q(centre)}\n")
    (ROOT / "web/src/app/mark.ts").write_text(ts)
    print("wrote brand/servera-mark.svg, servera-mark-white.svg, servera-icon.svg, web/public/favicon.svg, web/src/app/mark.ts")


if __name__ == "__main__":
    main()
