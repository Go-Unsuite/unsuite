#!/usr/bin/env python3
"""Export the site's geometric logo using only the Python standard library."""
from pathlib import Path
import struct
import zlib

ROOT = Path(__file__).resolve().parent
SIZES = (32, 64, 128, 256, 512, 1024, 2048)
VARIANTS = {
    'transparent': (None, '#23231f'),
    'cream': ('#f6f3eb', '#23231f'),
    'dark': ('#23231f', '#f6f3eb'),
}


def chunk(kind, data):
    return struct.pack('>I', len(data)) + kind + data + struct.pack('>I', zlib.crc32(kind + data))


def rgb(value):
    return tuple(bytes.fromhex(value[1:]))


def rectangles(ink):
    # The four outline edges reproduce the site's centered two-unit SVG stroke.
    return [(2, 4, 15, 6, ink), (2, 26, 15, 28, ink),
            (2, 6, 4, 26, ink), (13, 6, 15, 26, ink),
            (18, 5, 29, 27, '#f15a36')]


def png(size, background, ink):
    scale = size / 32
    rects = [(a*scale, b*scale, c*scale, d*scale, rgb(color))
             for a, b, c, d, color in rectangles(ink)]
    bg = rgb(background) if background else (0, 0, 0)
    rows = bytearray()
    cache = {}
    for y in range(size):
        key = tuple(max(0, min(y+1, bottom)-max(y, top)) for _, top, _, bottom, _ in rects)
        if key in cache:
            rows.extend(cache[key])
            continue
        start = len(rows)
        rows.append(0)
        for x in range(size):
            coverage = 0
            channels = [0., 0., 0.]
            for left, top, right, bottom, color in rects:
                area = max(0, min(x+1, right)-max(x, left)) * max(0, min(y+1, bottom)-max(y, top))
                coverage += area
                for i in range(3):
                    channels[i] += color[i] * area
            coverage = min(1, coverage)
            if background:
                rows.extend(round(channels[i] + bg[i]*(1-coverage)) for i in range(3))
                rows.append(255)
            elif coverage:
                rows.extend(round(c/coverage) for c in channels)
                rows.append(round(255*coverage))
            else:
                rows.extend((0, 0, 0, 0))
        cache[key] = rows[start:]
    header = struct.pack('>IIBBBBB', size, size, 8, 6, 0, 0, 0)
    return b'\x89PNG\r\n\x1a\n' + chunk(b'IHDR', header) + chunk(b'IDAT', zlib.compress(rows, 9)) + chunk(b'IEND', b'')


def main():
    for name, (background, ink) in VARIANTS.items():
        folder = ROOT / name
        folder.mkdir(exist_ok=True)
        bg = f'  <rect width="32" height="32" fill="{background}"/>\n' if background else ''
        svg = ('<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32">\n'
               '  <title>unsuite logo</title>\n' + bg +
               f'  <rect x="3" y="5" width="11" height="22" fill="none" stroke="{ink}" stroke-width="2"/>\n'
               '  <rect x="18" y="5" width="11" height="22" fill="#f15a36"/>\n</svg>\n')
        (folder / f'unsuite-logo-{name}.svg').write_text(svg)
        for size in SIZES:
            (folder / f'unsuite-logo-{name}-{size}.png').write_bytes(png(size, background, ink))


if __name__ == '__main__':
    main()
