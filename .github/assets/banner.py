#!/usr/bin/env python3
"""Draws the README's banner, light and dark: python3 .github/assets/banner.py"""

import re
from pathlib import Path

ASSETS = Path(__file__).resolve().parent
BRAND = ASSETS.parent.parent / "brand"

WIDTH, HEIGHT = 1280, 400
PITCH, TILE = 112, 96
BEND = 20

# Slots are (column, row) from the center. The logo covers columns -2 to 2 of row 0.
# Each server is wired to the logo through the empty slot next to it.
SERVERS = [
    ((-4, 0), (-3, 0)),
    ((3, -1), (2, -1)),
    ((-3, 1), (-2, 1)),
    ((4, 0), (3, 0)),
    ((-3, -1), (-2, -1)),
    ((3, 1), (2, 1)),
]

# Seconds
DROP_START, DROP_STAGGER = 0.3, 0.35
WIRE_AFTER_DROP, PULSE_AFTER_DROP = 0.5, 1.6
PULSE_LOOP = 4.8

BOUNCE = "cubic-bezier(.3,1.5,.5,1)"

THEMES = {
    "light": dict(logo="logo.svg", bg="#F4F5F8", tile="#FFFFFF", line="#DDE0E8", slot="#A9B1C6",
                  wire="#8FA0CC", pulse="#1C398E", rack="#EEF0F5", rack_line="#C3C9D9", bar="#A9B1C6",
                  led="#16A34A", glow="#1C398E", glow_opacity=".10"),
    "dark": dict(logo="logo-dark.svg", bg="#0B0D14", tile="#161922", line="#2A2F3D", slot="#46506B",
                 wire="#4A5F9E", pulse="#A9C0FF", rack="#20242F", rack_line="#3B4256", bar="#5A6480",
                 led="#4ADE80", glow="#3B63D9", glow_opacity=".26"),
}


def under_logo(slot):
    return slot[1] == 0 and abs(slot[0]) <= 2


def center(slot):
    return WIDTH // 2 + slot[0] * PITCH, HEIGHT // 2 + slot[1] * PITCH


def delay(seconds):
    return f"animation-delay:{seconds:.2f}s"


def style():
    return "\n".join([
        ".pulse{opacity:0}",
        "@media (prefers-reduced-motion:no-preference){",
        ".drop{transform-box:fill-box;transform-origin:center}",
        f".drop{{animation:drop .7s {BOUNCE} backwards}}",
        ".wire{animation:wire .7s ease-out backwards}",
        f".pulse{{opacity:1;animation:pulse {PULSE_LOOP}s ease-in-out infinite backwards}}",
        "@keyframes drop{0%{opacity:0;transform:translateY(-36px) scale(.8)}45%{opacity:1}}",
        "@keyframes wire{0%{stroke-dashoffset:100}}",
        "@keyframes pulse{0%{stroke-dashoffset:14}30%,to{stroke-dashoffset:-101}}",
        "}",
    ])


def rounded(x, y, width, theme):
    return (f'<rect x="{x + .5}" y="{y + .5}" width="{width - 1}" height="{TILE - 1}" rx="24" '
            f'fill="{theme["tile"]}" stroke="{theme["line"]}"/>')


def route(server, through):
    x, y = center(server)
    corner, _ = center(through)
    side = 1 if corner > x else -1
    start = x + side * TILE // 2
    if server[1] == 0:
        return f"M{start} {y}H{corner + side * TILE // 2 + side * (PITCH - TILE)}"
    down = -server[1]
    end = HEIGHT // 2 - down * TILE // 2
    return f"M{start} {y}H{corner - side * BEND}Q{corner} {y} {corner} {y + down * BEND}V{end}"


def wire(i, server, through, theme):
    path = route(server, through)
    dropped = DROP_START + i * DROP_STAGGER
    return (f'<path class="wire" style="{delay(dropped + WIRE_AFTER_DROP)}" d="{path}" pathLength="100" '
            f'stroke-dasharray="100" stroke="{theme["wire"]}" stroke-width="2"/>'
            f'<path class="pulse" style="{delay(dropped + PULSE_AFTER_DROP)}" d="{path}" pathLength="100" '
            f'stroke-dasharray="14 200" stroke-dashoffset="14" stroke="{theme["pulse"]}" stroke-width="3" stroke-linecap="round"/>')


def server_tile(i, server, theme):
    x, y = center(server)
    units = "".join(
        f'<rect x="{x - 23}" y="{top}" width="46" height="19" rx="6" fill="{theme["rack"]}" stroke="{theme["rack_line"]}" stroke-width="1.5"/>'
        f'<circle cx="{x - 13}" cy="{top + 9.5}" r="3" fill="{theme["led"]}"/>'
        f'<path d="M{x + 1} {top + 9.5}h13" stroke="{theme["bar"]}" stroke-width="2.5" stroke-linecap="round"/>'
        for top in (y - 21.5, y + 2.5)
    )
    return (f'<g class="drop" style="{delay(DROP_START + i * DROP_STAGGER)}">'
            f"{rounded(x - TILE // 2, y - TILE // 2, TILE, theme)}{units}</g>")


def logo_tile(theme):
    x, y = center((0, 0))
    width = 5 * PITCH - (PITCH - TILE)
    svg = (BRAND / theme["logo"]).read_text()
    view_box = re.search(r'viewBox="([^"]+)"', svg).group(1)
    body = svg[svg.index(">") + 1 : svg.rindex("</svg>")]
    return (f"{rounded(x - width // 2, y - TILE // 2, width, theme)}"
            f'<svg x="{x - 139.6}" y="{y - 26}" width="279.2" height="52" viewBox="{view_box}">{body}</svg>')


def banner(theme):
    x, y = center((0, 0))
    taken = {slot for pair in SERVERS for slot in pair}
    empty = [(c, r) for r in range(-2, 3) for c in range(-6, 7) if not under_logo((c, r)) and (c, r) not in taken]
    slots = "".join(
        f'<rect x="{cx - TILE // 2}" y="{cy - TILE // 2}" width="{TILE}" height="{TILE}" rx="24"/>'
        for cx, cy in map(center, empty)
    )
    return "\n".join([
        f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {WIDTH} {HEIGHT}" width="{WIDTH}" height="{HEIGHT}" role="img">',
        "<title>deploykit</title>",
        f"<style>{style()}</style>",
        "<defs>",
        f'<radialGradient id="glow"><stop stop-color="{theme["glow"]}" stop-opacity="{theme["glow_opacity"]}"/>'
        f'<stop offset="1" stop-color="{theme["glow"]}" stop-opacity="0"/></radialGradient>',
        f'<radialGradient id="fade" gradientUnits="userSpaceOnUse" cx="0" cy="0" r="1" gradientTransform="translate({x} {y}) scale(640 330)">'
        '<stop offset=".45" stop-color="#fff"/><stop offset="1" stop-color="#fff" stop-opacity="0"/></radialGradient>',
        f'<mask id="edges" maskUnits="userSpaceOnUse" x="0" y="0" width="{WIDTH}" height="{HEIGHT}">'
        f'<rect width="{WIDTH}" height="{HEIGHT}" fill="url(#fade)"/></mask>',
        f'<clipPath id="corners"><rect width="{WIDTH}" height="{HEIGHT}" rx="24"/></clipPath>',
        "</defs>",
        '<g clip-path="url(#corners)">',
        f'<rect width="{WIDTH}" height="{HEIGHT}" fill="{theme["bg"]}"/>',
        f'<ellipse cx="{x}" cy="{y}" rx="600" ry="320" fill="url(#glow)"/>',
        f'<g mask="url(#edges)" fill="none" stroke="{theme["slot"]}" stroke-width="1.5" stroke-dasharray="4 6">{slots}</g>',
        '<g fill="none">',
        *(wire(i, server, through, theme) for i, (server, through) in enumerate(SERVERS)),
        "</g>",
        *(server_tile(i, server, theme) for i, (server, _) in enumerate(SERVERS)),
        logo_tile(theme),
        "</g>",
        "</svg>",
        "",
    ])


for name, theme in THEMES.items():
    (ASSETS / f"banner-{name}.svg").write_text(banner(theme))
