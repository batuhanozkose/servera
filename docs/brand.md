# The Servera mark

A circle split in two by a road shaped like an S.

![The Servera mark](../brand/servera-mark.svg)

## The story

The circle is a whole world: your servers, your projects, everything you run. The road is the way
through it, and it is yours: it starts wide where you stand (lower left) and narrows where it goes
(upper right), as a road does in perspective. Its shape is an S, for Servera, and a nod to the rails
many of us came from, without copying them.

The road is laid the way railways and highways lay a curve: it turns gradually from straight to its
tightest and back to straight, so nothing on it ever jerks. Both bends are the same bend, turned half
a circle. That is the product's promise too: moving your apps should feel like that road, smooth all
the way.

## Construction

Nothing in the mark is drawn by hand; [`brand/source/mark.py`](../brand/source/mark.py) computes it:

- A circle of radius 12.4 in a 32-unit box.
- The road's centre line: its curvature grows from zero at the centre (where the S changes hand),
  peaks a third of the way out and falls to zero again before the edge, so the road leaves the circle
  straight. Each bowl turns 120°. The lower bowl is the upper one turned 180°.
- The road's width grows from 1.7 at the far end to 6.2 at the near end, along a smoothstep, so it
  has no corner either.
- Each half is one filled path: the road's edge as about 30 cubic Béziers, closed by the circle's arc.
  No masks or clipping, so it renders the same in a browser, a design tool and a favicon.

To change the mark, change the numbers at the top of `mark.py` and run it, then render the PNGs:

```bash
python3 brand/source/mark.py
```

```bash
brand/source/rasterize.sh
```

`mark.py` writes the SVGs in `brand/`, `web/public/favicon.svg` and `web/src/app/mark.ts` (the paths
the dashboard draws). `rasterize.sh` renders the PNG icons with headless Chrome.

## Files

| File | Use |
|---|---|
| `brand/servera-mark.svg` | The mark in ink (`#0a0a0b`), on light backgrounds |
| `brand/servera-mark-white.svg` | The mark in white, on dark backgrounds and photos |
| `brand/servera-icon.svg`, `brand/servera-icon-1024.png` | App icon: full bleed, the platform rounds the corners |
| `web/public/favicon.svg` | Tab icon; dark ink in light mode, light in dark mode |
| `web/public/apple-touch-icon.png`, `icon-192.png`, `icon-512.png` | Home screen and web app icons |

## Use

- **One colour.** The mark is a single colour: ink on light, white (or `#f5f5f7`) on dark. No
  gradients, outlines, shadows or second colours inside it.
- **Size.** It reads down to 16 px. Below 24 px, use the mark alone, without the name.
- **Clear space.** Keep at least a quarter of the circle's diameter free around it.
- **Lockup.** The mark, then "Servera" in the system font at weight 600 with tight tracking
  (−0.03em), the name's cap height about half the mark's diameter, the gap a third of the diameter.
- **Don't** rotate, mirror, stretch or recolour it, close the road, or put the road in a different
  colour from the halves: the road is the background showing through.

## Motion

The mark has one movement: the road opens. The circle starts whole, and the road is uncovered from
where you stand to where it goes, along its own line, so the front of the opening stays square to the
road (1.1 s, ease-in-out). It plays:

- on the sign-in and setup pages, as the page appears;
- in the dashboard's bar, once after the page loads (not on every page change);
- as the loader for a whole page or the project canvas: the road opens, rests, and closes again
  behind from the same end, like a road travelled, for as long as the wait lasts (2.4 s a cycle).
  Lists and panels inside a page keep their skeletons, which show the shape of what is coming.

Reduced Motion shows the mark open and still. The animation is a wide stroke along the centre line,
clipped to the road, whose dash slides off; it is not drawn with an SVG mask, because Chrome does not
repaint animations inside masks.
