# unsuite marketing logos

Exports of the existing mark in `site/favicon.svg` and `site/index.html`.
The geometry, proportions, and orange (#f15a36) match the website.

| Version | Use |
| --- | --- |
| `transparent/` | Transparent background with a charcoal outline, for light backgrounds |
| `cream/` | Website cream background (#f6f3eb), for avatars and square placements |
| `dark/` | Charcoal background (#23231f) with a cream outline, for dark placements |

Each version includes PNGs at 32, 64, 128, 256, 512, 1024, and 2048 pixels square,
plus an SVG that scales to any size. The SVGs contain shapes only and require no fonts.

Use 32-128px for small UI placements, 256-512px for avatars and email assets,
and 1024-2048px for large digital placements. Prefer SVG for print or layouts
that need arbitrary scaling. Preserve the square aspect ratio and existing padding.

Regenerate all exports with `python3 marketing/logos/export.py` (no dependencies).
These files are exports: update the exporter when the source logo changes, then regenerate.
