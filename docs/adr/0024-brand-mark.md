# 0024. The brand mark

- **Status:** Accepted
- **Date:** 2026-12-08

## Context

Servera will be published as open source, and its mark will spread with every installation,
screenshot and fork: changing it later is expensive. The placeholder (three lines in a rounded
square) said nothing about the product and looked like a generic menu icon.

## Decision

The mark is a circle split in two by an S-shaped road, wide where you stand and narrow where it goes
([brand guide](../brand.md)). It is computed, not drawn: the road's centre line eases its curvature
from straight to the bend and back (as railways and highways lay curves), both bowls are the same bend
turned 180°, and each half of the circle is one filled path. The generator, `brand/source/mark.py`,
is the source of truth; every SVG, PNG and the dashboard's paths are made from it.

The mark is one colour. It opens its road once on the sign-in page and in the dashboard's bar, and a
looping version is the loader for whole-page waits.

## Alternatives considered

- **Generated images** (several rounds from an image model): useful for exploring, but their curves
  were uneven and they cannot be edited or reproduced exactly. The final concept came from one of
  them and was rebuilt as geometry.
- **The road traced from a generated image** (fitted Béziers): faithful, but it kept the image's
  uneven bends: one tight, one loose.
- **Abstract marks** (a horizon over water, stacked shapes): they read as icons rather than as a
  name, and did not carry the "your own road" idea.
- **A deeper S** (bowls turning 130° or 140°): more letter-like, but the bowls start to close around
  the halves and the road reads less as a road. 120° balances the two.

## Consequences

- The mark's geometry lives in one script; changing it means changing a few numbers and rerunning it.
- The dashboard draws the mark from generated paths (`web/src/app/mark.ts`) and takes the text
  colour, so it follows the light and dark themes with no extra assets.
- The favicon follows the system's appearance; the app icons are PNGs rendered by headless Chrome
  (`brand/source/rasterize.sh`), so rendering them needs Chrome, nothing else.
- The design explorations stay out of the repository; the guide records the reasoning.
