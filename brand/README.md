# deploykit brand

deploykit should feel **calm and precise**: infrastructure that looks engineered, not decorated. Neutrals carry the interface, one blue belongs to the brand, and every shape sits on a grid. When a choice is open, take the quieter one.

## Principles

Every screen is checked against four ideas:

- **Calm.** Neutral zinc everywhere. Colour is spent on state and on one accent, never on decoration.
- **Precise.** One type scale, one spacing scale, one radius family. Machine output in mono.
- **Problems first.** Healthy things step back to secondary text; what failed, stalled or needs a decision keeps full ink.
- **One primary.** At most one solid button per view. Everything else is secondary, ghost or a link.

## The logo

A ring with a 90° wedge cut from its base, so an upward caret rises inside it, white on a blue tile, beside the word "Deploykit". It is the founder's hand-drawn mark, redrawn so the ring and caret share one weight and the silhouette is a true circle.

| File | Use |
|---|---|
| `logo.svg` | The lockup on light backgrounds. |
| `logo-dark.svg` | The lockup on dark backgrounds. |
| `mark.svg` | The tile alone, above 20px: app icons, avatars, the auth pages. |
| `mark-small.svg` | The tile at 20px and under: favicons, tabs, dense lists. Its ring is heavier, so the counters stay open. |

In the dashboard, use `<Logo>` and `<LogoMark size>` from `ui/src/components/Logo.tsx`; they draw these same paths, and `LogoMark` switches to the small cut at 20px and under by itself. `ui/public/favicon.svg` is a copy of `mark-small.svg`, and `ui/public/favicon.ico` the same cut rendered at 16, 32 and 48px for browsers and tools that ask for `/favicon.ico`; `ui/public/apple-touch-icon.png` is the mark full-bleed at 180px, since iOS rounds the corners itself.

Use the files as they are:

- **The mark lives in its tile.** The ring and caret alone sit close to the generic chevron-in-circle UI icon; the tile and exact geometry are what make it deploykit's. Take it from these files, never from an icon set.
- **The lockup is fixed.** The tile is 1.46× the word's cap height, centred on the capitals, with a gap of 0.29 tile. The word keeps its spacing (l–o opened, y–k closed, k–i opened so they don't fuse when small). Scale the whole lockup; never rebuild, retrack or retype it.
- **Clear space** is at least the tile's corner radius on every side.
- **Smallest sizes:** the lockup at 24px tall (`<Logo>` always draws the full tile); below that, use the tile alone, down to 16px in the small cut.
- **Keep it flat.** The tile is solid blue-900 and the mark solid white: no recolouring, gradients, glows or drop shadows.
- **On dark surfaces** the blue tile is only about 1.9:1 against zinc-950, so its edge fades. Until a dark variant is drawn, give the tile a 1px inner rim of white at 10–15%, following its corners, wherever it sits on zinc-800 or darker. The original drawing's gradient rim did the same job.

### Geometry

For anyone redrawing or extending the mark. All values are on a 64-unit grid.

| | Full (above 20px) | Small cut (20px and under) |
|---|---|---|
| Ring outer radius | 22 | 24 |
| Ring weight | 8 | 8 |
| Ring centre (y) | 34, below the grid's middle: the open base makes it look high otherwise | 36 |
| Notch | 90°; the caret's centreline meets at the ring's centre, so caret and ring share the weight | same |
| Tile | Eased corners, not a plain `rx`, so curvature eases in | Slightly smaller corners |

At 32px these land the ring's edges on whole pixels, so keep them when re-exporting. The ring's weight is 0.36 of its radius, heavier than the original drawing's 0.29, so it holds its own beside the bold word.

## Colour

Tailwind v4's palette only, so the brand and the dashboard share one source. The brand colour is blue-900 `#1C398E`, the logo tile; on dark, blue-300 `#8EC5FF` where a brand accent must read.

Components name a **token**, never a shade. The token's name is its Tailwind class (`--surface` is `bg-surface`, `--muted` is `text-muted`, `--line` is `border-line`), so dark mode comes from the token values alone. A component never holds a hex value or a raw zinc class.

Blue is spent in two places only: `--accent`, the active tab's underline, once per screen; and `--focus`, the focus ring. Primary buttons are zinc, links and selection are drawn in `--fg`, and status colours stay apart from the brand, so state and brand never blur.

### Tokens

Light and dark are two sets of values for the same names.

| Token | Light | Dark | Role |
|---|---|---|---|
| **Surfaces** | | | |
| `--frame` | `zinc-200` 30% on `zinc-100` | black 30% on `zinc-950` | The frame around the page: header and tabs |
| `--frame-hover` | `zinc-200` | `zinc-800` | Hover on the frame: crumbs and icon buttons in the header |
| `--frame-hover-active` | `zinc-300` | `zinc-700` | Pressed on the frame |
| `--page` | `zinc-50` | `zinc-900` 40% on `zinc-950` | The page panel, card footers |
| `--surface` | `white` | `zinc-900` | Card, input, raised surfaces |
| `--inset` | `zinc-100` | `zinc-950` | Inset areas: logs, code, segmented track |
| `--hover` | `zinc-100` | `zinc-800` | Selected row, button hover |
| `--page-hover` | `zinc-200` 70% over `zinc-50` | `zinc-800` | A selection drawn on `--page`: the current SectionNav link |
| `--hover-active` | `zinc-200` | `zinc-700` | Secondary, ghost and danger button pressed |
| `--row-hover` | `zinc-100/70` | `zinc-800/50` | Row hover: between the card and the selected fill |
| **Floating layers** | | | |
| `--float` | `white` | `zinc-800` | Floating surface: menus, toasts, dialogs |
| `--float-hover` | `zinc-100` | `zinc-700` | Keyboard or pointer highlight inside floating layers; selection is a tick |
| `--float-footer` | `zinc-50` | `zinc-900` | Footer bar of dialogs and the palette |
| **Lines** | | | |
| `--line` | `zinc-200` | `zinc-800` | Dividers, card borders |
| `--control` | `zinc-300` | `zinc-700` | Input and button borders, meter track |
| `--check` | `zinc-500` | `zinc-500` | Unchecked checkbox and radio border, switch track: 3:1 on cards |
| `--float-line` | `zinc-200` | `zinc-700` | Border of floating layers: menus, dialogs, toasts |
| `--float-control` | `zinc-300` | `zinc-600` | Border of a secondary button on a floating layer, which has no fill there |
| **Text** | | | |
| `--fg` | `zinc-900` | `zinc-100` | Primary text |
| `--muted` | `zinc-600` | `zinc-400` | Secondary text, icons |
| `--subtle` | `zinc-500` | `zinc-400` | Placeholder, disabled hint. In dark it equals muted: zinc-500 fails AA on zinc-900 |
| `--muted-float` | `zinc-600` | `zinc-300` | Secondary text on a highlighted menu or palette row |
| **Actions and accent** | | | |
| `--primary` | `zinc-900` | `zinc-50` | Primary button fill |
| `--primary-hover` | `zinc-700` | `zinc-200` | Primary button hover: lighter in light, darker in dark |
| `--primary-active` | `zinc-800` | `zinc-300` | Primary button pressed, with an inner shadow |
| `--on-primary` | `white` | `zinc-950` | Text on primary |
| `--destructive` | `red-600` | `red-600` | Destructive confirm fill |
| `--destructive-hover` | `red-700` | `red-700` | Destructive confirm hover |
| `--destructive-active` | `red-800` | `red-800` | Destructive confirm pressed |
| `--on-destructive` | `white` | `white` | Text on the destructive button |
| `--accent` | `blue-900` | `blue-300` | Brand accent: the active tab underline only |
| `--focus` | `blue-600` | `blue-400` | Focus ring |
| **Status** | | | |
| `--success` | `green-700` | `green-400` | Success icon. Words on a success tint use success-fg |
| `--warning` | `amber-700` | `amber-400` | Warning icons, meter fills and chart lines past a threshold; words stay --fg |
| `--error` | `red-700` | `red-400` | Error icon and text: AA on selected and hovered rows |
| **Status tints** | | | |
| `--success-tint` | `green-50` | `green-950/40` | Success tint |
| `--success-line` | `green-200` | `green-800/50` | Success tint border |
| `--success-fg` | `green-800` | `green-300` | Text on success tint |
| `--warning-tint` | `amber-50` | `amber-500/10` | Warning tint |
| `--warning-line` | `amber-200` | `amber-500/30` | Warning tint border |
| `--warning-fg` | `amber-800` | `amber-300` | Text on warning tint |
| `--error-tint` | `red-50` | `red-950/40` | Error tint |
| `--error-line` | `red-200` | `red-800/50` | Error tint border |
| `--error-fg` | `red-700` | `red-300` | Text on error tint |
| **Data** | | | |
| `--data` | `zinc-700` | `zinc-300` | Meter fill, chart line |
| `--data-2` | data 58% on surface | data 58% on surface | Second chart series: p50, 3xx |
| `--data-quiet` | data 30% on surface | data 30% on surface | Quiet columns; the emphasised one is fg |
| `--threshold` | `zinc-400` | `zinc-600` | Chart threshold |

### Wiring the tokens

`ui/src/index.css` holds both themes. Once the tokens are there, that file is the source of truth for their values; this table stays the source for their roles.

- `:root` sets the light values from Tailwind's own variables (`--page: var(--color-zinc-50)`), and `.dark` after it sets the dark ones. Shades written with a slash above are `color-mix(in oklab, <shade> <n>%, transparent)`, dark `--page` is `color-mix(in oklab, zinc-900 40%, zinc-950)`, and `--frame` is `color-mix(in oklab, zinc-200 30%, zinc-100)` in light and `color-mix(in oklab, black 30%, zinc-950)` in dark. AppHeader points `--hover` and `--hover-active` at the frame's two, so every control in it hovers a step off the frame; `--data-2` and `--data-quiet` are `color-mix(in srgb, var(--data) 58%|30%, var(--surface))`.
- `@custom-variant dark (&:where(.dark, .dark *));` makes `dark:` follow the class.
- `@theme inline` maps each token to a class: `--color-surface: var(--surface)` and so on for every colour, `--shadow-e1: var(--e1), var(--hl)` for e1 to e3, and `--text-ui: 0.8125rem; --text-ui--line-height: 1.25rem` for the 13px size.
- The theme defaults to System. The account menu offers Light, Dark and System. An inline script in `index.html` sets `.dark` on `<html>` before first paint, from the saved choice or `prefers-color-scheme`, and follows the system while the choice is System.

### Status

Green, amber and red mean state, nothing else, and always come with an icon or a word. One exception: an activity calendar (`CalendarHeatmap` with `tone="color"`) may shade busy days green, because more activity is good news. It counts, it never reports health, and it never sits inside a status.

- **Problems first.** Healthy states step back to `--muted`; problem words keep `--fg`, and the status colour goes on the icon. Status words keep these colours inside menus too.
- `--success` colours icons only; success words on a tint use `--success-fg`. `--warning` colours icons, meter fills and chart lines past a threshold; warning words stay `--fg`. `--error` may colour text, and holds AA on hovered and selected rows.
- Running and queued use `--muted` icons. Unreachable is red with the ban icon, never the error cross.

`StatusLabel` is the one component for every state word. Pick the kind by meaning; the word can vary.

| Kind | Words | Look |
|---|---|---|
| healthy | Healthy, Live, Running, Active | Bare check in `--success`, word in `--muted`: steps back |
| finished | Replaced, Superseded, Finished | A past success; steps back further |
| running | Building, Deploying, Provisioning | Spinner in `--muted`. Never a service that is up: that is healthy |
| queued | Queued, Waiting, Scheduled | Clock in `--muted` |
| warning | Disk almost full, Degraded, Expiring soon | Warning icon in `--warning`, word in `--fg` |
| error | Failed, Error, Rejected | Circled x in `--error` |
| unreachable | Unreachable, Offline, Stopped unexpectedly | Ban icon in `--error` |
| stopped | Cancelled, Stopped on purpose | Stop icon in `--muted` |

### Contrast

- Every text token passes WCAG AA on every surface it sits on, hovered rows and floating layers included. The tightest pair is `--subtle` on `--row-hover`, 4.51:1.
- `--control` borders on inputs and buttons sit under 3:1 on purpose: a field is found by its label. Where a border alone carries state (checkbox, radio, switch track, input hover) it uses `--check`, 3:1 on cards.
- Inputs never fill on hover, only the border changes, so placeholders stay on `--surface`. `--subtle` sits on `--hover` or `--inset` only inside disabled controls, which WCAG exempts.
- `--subtle` equals `--muted` in dark, because zinc-500 fails AA on zinc-900.

## Type

The wordmark is artwork, drawn only from the files above. Interface text uses Tailwind's default sans stack, and anything a machine produced uses its mono stack. In running text the product is written **deploykit**, lowercase, as the dashboard and docs already do; the logo's "Deploykit" belongs to the logo.

Body text and controls are 13px (`text-ui`), the size that keeps an operator screen dense without feeling cramped. Hierarchy comes from weight and colour before size.

### Roles

These are the only sizes. A new size needs a new role here first.

| Role | Size/line · weight | Tailwind |
|---|---|---|
| Page title | 24/32 · 600 · −0.015em | `text-2xl/8 font-semibold tracking-[-0.015em]` |
| Page title, identifier | 24/32 · 600 · mono · −0.03em | `font-mono text-2xl/8 font-semibold tracking-[-0.03em]` |
| Dialog title, live commit | 16/24 · 600 | `text-base font-semibold` |
| Section title | 14/20 · 600 | `text-sm font-semibold` |
| Row title | 14/20 · 500 | `text-sm font-medium` |
| Page subtitle, facts, tabs | 14/20 · 400 · muted; the active tab 500 in `--fg` | `text-sm text-muted` |
| Body and controls | 13/20 · 400 | `text-ui` |
| Meta, table headers | 12/16 · 400 · muted | `text-xs text-muted` |
| Group label | 12/16 · 500 | `text-xs font-medium` |
| Metric | 24/28 · 600 · tabular | `text-2xl/7 font-semibold tabular-nums tracking-[-0.015em]` |
| Metric unit | 13 · 500 · muted | `text-ui font-medium text-muted` |
| Mono | 13/20; 12/16 in meta | `font-mono text-ui` |
| Log line | 12/20 · 400 · mono | `font-mono text-xs leading-5` |
| Avatar initials | 12, 13 or 24 by the avatar's size · 500 | `text-xs`, `text-ui` or `text-2xl`, `font-medium` |

- **Weights:** 400 for reading; 500 for what you act on or scan for (row titles, labels, the active tab, medium and large buttons); 600 for titles. Small buttons inside rows stay 400 so they never outweigh the row title.
- **Mono is for machine output:** hosts, IPs, hashes, branches, paths, commands, log lines and IDs. Site and server names are always mono, in titles and sentences too. Sentences stay sans. A name inside a translated sentence goes in as `mono(name)` and the sentence is drawn with `MonoText`, so a translation can move it.
- **Numbers** use tabular figures everywhere, so columns and live counters hold still. Right-align numbers in tables unless a bar sits under them. The percent sign is full size, part of the number; only M, ms, GB, /min and days drop to the Metric unit.
- **Separators:** row meta separates its facts with 12px gaps. Small dots are only for page header facts, card header facts, status strips and chart annotations.

### Times and durations

One way to write every time, so nobody picks their own. Times are sans with tabular figures; only log lines set them in mono. Every time or date shown has a `Tooltip` with the full date, seconds and timezone: Tue 15 Dec 2026, 12:58:04 CET.

| Kind | Example | Rule |
|---|---|---|
| Clock time | 12:58 | 24-hour, no "Today" prefix: Started 12:58 |
| Recent day | Yesterday 17:20 | then the weekday for 2 to 6 days back: Mon 17:20 |
| Older date | 2 Dec | the year only outside this year: 2 Mar 2027 |
| Seconds | 12:56:49 | only in log lines, a Details "Started" value and the "as of" stamp on live data that has stopped; milliseconds only in the log table |
| Duration | 1m 42s | 45s, 2m 4s, 3h 46m, 41 days; no zero units, no padded seconds; a running one adds "so far" |
| Span | since 09:12 | and "for 3h 46m", for something still going on |
| Freshness | Checked 20 seconds ago | "ago" only for how fresh a push or a check is |

### Icons

One outline set on a 24 grid, 1.6px stroke, round caps and joins, in the Lucide style so a missing glyph can come from Lucide. 16px beside 13 and 14px text, 14px in 12px meta and switchers. Icons take `--muted` unless they carry a state.

- An icon always comes with a word, except in an icon button, which has an `aria-label` and a tooltip.
- One metaphor per action: the gear opens settings, the trash deletes, the external arrow opens a new tab, the power symbol reboots.
- Error and failed are always the circled x; the bare x only closes or removes. Unreachable is always the ban icon.
- Healthy and done use the bare check in a `StatusLabel`. A toast, alert or notification leads with the circled check. A done numbered step swaps its numeral for a check in the same circle, on `--success-tint`.

The set today:

- **Actions:** deploy (rocket), redeploy, terminal, copy, paste, settings, delete, add, more actions, download, upload, invite, reboot (power), zoom in, zoom out.
- **Objects:** server, members, storage (backup destinations), profile, security (password, passkeys and the accounts you log in with), passkey, sessions (signed-in devices), API token, appearance, site, repository, branch, commit, cloud, SSH key, secret, show, hide, logs, alerts, guide, shortcuts.
- **State:** healthy and done (check), success leading (circled check), error (circled x), warning, unreachable (ban), running (spinner), queued (clock), waiting step (hollow ring), stopped, paused, info, increase.
- **Navigation:** search, filter, back, open, expand, switch, go to, external, sign out, close, light theme, dark theme.

## Space, corners and lines

Tailwind's spacing scale on a 4px base. Pick by elimination between neighbours, with more space around a group than inside it.

| Space | Used for |
|---|---|
| 2 | Row title to its meta line |
| 4 | Icon to a short label in badges and links |
| 6 | Icon to its label, label to input, input to hint |
| 8 | Between buttons, between controls in a toolbar |
| 10 · 14 | Control padding only: inputs and small buttons 10, large buttons 14 |
| 12 | Between the columns inside a row |
| 16 | Toolbar to table, between fields in a form |
| 20 | Card padding at the sides, card header |
| 24 | Between cards, column gutter, page header to content |
| 32 | Page top padding |
| 48 · 64 | Between unrelated regions of long pages |

### Row heights

Density is deliberate: a few fixed heights, chosen by what the row holds.

| Row | Height | Where |
|---|---|---|
| Log line | 20 | Lines in a build log, mono 12 |
| Compact row | 32 | Menu items, key-value lists, log table rows |
| Table header | 36 | Column labels |
| Band | 36 | A group's name, or the reason the rows under it can't be chosen, inside an option table |
| Option row | 40 | Option lists and option tables inside a form |
| One-line row | 44 | Services, firewall, activity, link rows |
| One-line row with a control or meter | 48 | Domains, DNS records, top paths |
| Card header | 48 | Title and link |
| Picker row | 48 | Two lines inside a picker list |
| Two-line row | 56 | Deployments, sites |
| Rich row | 64 | Attention items, stat rows, server rows with meters |
| Card row with meters | 80 | The servers card on the overview |

### Layout

Every page after logging in sits in a **frame**. The header and tabs lie on `--frame`, and the page lies in a panel under them: `--page`, a 1px `--line` border, 12px corners, 8px in from the window's sides and bottom. The panel scrolls on its own and starts each place at its top, so the header, the tabs and the panel's edges stay put. The active tab's underline rests on the panel's top edge. In light the frame is a shade darker than the panel; in dark it is a shade darker too, which is why dark `--page` is lifted off zinc-950.

Inside the panel, a 1248px content column, centred, with 32px of page padding on top. Two-column pages put a flexible main column beside a fixed 400px side column, 24px apart. The auth pages have no frame.

The dashboard is built for a laptop and still works in a narrow window or on a phone when something breaks at night. The widths are set by the content:

- **1024 and up:** two columns.
- **640 to 1023:** the side column moves under the main one; tabs scroll sideways under a fade; the header keeps the mark, scope and search.
- **Below 640:** the panel meets the window's sides and bottom and loses its side borders and corners. 16px page padding for text. Cards run to the window edges and lose their side borders and corners; their 20px sides become 16, so rows, headers and footers sit on the page's gutter. Table rows fold into two lines: the title on line 1, the status and facts on line 2, the ⋯ action on the right. Row actions keep a 16px icon with a 44px hit area. Search becomes an icon that opens the palette, and the team crumb hides. Page header actions drop to their own row: the primary keeps its label, everything else moves into ⋯. A row with an open problem keeps its fix labelled (Replace token, Resend). A four-up stat row becomes a 2×2 grid split by hairlines. A pipeline becomes a timeline. A filter bar puts search on its own row and collapses its selects into one Filters button with a count.

### Corners

Nested elements take a smaller radius than their container.

| Radius | Tailwind | For |
|---|---|---|
| 4 | `rounded` | Badges, tokens, kbd, menu items |
| 6 | `rounded-md` | Buttons, inputs |
| 8 | `rounded-lg` | Cards, menus, toasts |
| 12 | `rounded-xl` | Dialogs, the command palette, the page panel |
| full | `rounded-full` | Avatars, the switch |

One exception: the log-in page's app wall uses tiles of 72 and 88px whose corners keep the deploykit tile's 64:12 proportion (13.5 and 16.5px), so the wall is made of deploykit-shaped tiles.

### Lines

Five border tokens, plus a dashed `--control` line for drop zones and a 1px `--fg` rim at 10% over a picture's edge.

- `border-line`: cards and the dividers between rows.
- `border-control`: inputs and buttons.
- `border-check`: checkboxes, radios and input hover; the strongest, for small controls that must read as boxes.
- `border-float-line`: menus, dialogs, toasts.
- `border-float-control`: a secondary button on a floating layer, which has no fill there.

## Elevation

Hairline borders plus a shadow that grows with the layer. On light, the shadows do the lifting. On dark, where shadows vanish against the dark page, floating layers step up to a lighter surface, take the stronger `--float-line` border and a faint top highlight. Assign a level by where an element sits, never by how important it is: a card stays at e1 however urgent its content.

| Level | Class | For |
|---|---|---|
| e0 · page | none | The frame, the page panel and anything flush with them: header, tabs, inline alerts |
| e1 · resting | `shadow-e1` | Cards, inputs, secondary buttons, the selected segment |
| e2 · floating | `shadow-e2` | Menus, popovers, tooltips, toasts |
| e3 · modal | `shadow-e3` | Dialogs and the command palette, over `--scrim` |

In dark, e2 and e3 share the zinc-800 surface; the scrim is what sets a dialog apart from a menu. The shadows are Tailwind's `shadow-xs`, `shadow-lg` and `shadow-2xl`, re-weighted per theme. `--hl` is the dark theme's 1px top highlight and a no-op in light, so every raised surface writes `box-shadow: var(--eN), var(--hl)`; the `shadow-eN` classes already do. The page panel is the one exception: it is e0, set off by its border and, in light, the e1 shadow alone (`shadow-[var(--e1)]`), never the highlight, since nothing sits above it.

| | Light | Dark |
|---|---|---|
| `--e1` | `0 1px 2px 0 rgb(0 0 0 / .05)` | `0 1px 2px 0 rgb(0 0 0 / .4)` |
| `--e2` | `0 10px 15px -3px rgb(0 0 0 / .08), 0 4px 6px -4px rgb(0 0 0 / .08)` | `0 10px 15px -3px rgb(0 0 0 / .5), 0 4px 6px -4px rgb(0 0 0 / .5)` |
| `--e3` | `0 25px 50px -12px rgb(0 0 0 / .25)` | `0 25px 50px -12px rgb(0 0 0 / .8)` |
| `--hl` | `0 0 #0000` | `inset 0 1px 0 rgb(255 255 255 / .04)` |
| `--scrim` | `rgb(9 9 11 / .28)` | `rgb(0 0 0 / .5)` |

### Motion

Movement explains where a layer came from and nothing more.

| What | Moves | Time | Easing |
|---|---|---|---|
| Hover, press, focus | Colour and shadow only | 100ms | ease-out |
| Menus, tooltips | Fade in, 4px from the trigger | 150ms | ease-out |
| Toasts | Fade in, 8px up from the corner | 200ms | ease-out |
| Dialogs, palette | Fade and scale from 98%; the scrim fades | 200ms | ease-out |
| A dialog stacked over another | The one behind recedes and returns | 200ms | ease-out |
| Anything leaving | Fade out, no movement | 100ms | ease-in |
| Meters, progress | Width eases to the new value | 300ms | ease-in-out |
| Tab underline | Slides and resizes to the new tab | 200ms | ease-out |
| SectionNav fill | Slides and resizes to the new section | 200ms | ease-out |

- With `prefers-reduced-motion`, every movement becomes a plain 150ms fade.
- Live numbers change in place, without counting up.
- Nothing loops except the spinner and the log cursor. Skeletons are static.

## Words

- A button is a verb that says what happens: Deploy, Reboot server, Add server. Never "OK" or "Submit".
- A hint says what a value is for; an error says how to fix it.
- Feedback says what happened, what it means for visitors, then what to do: "Build failed at npm run build. The previous deployment is still live. Nothing changed for visitors."
- Facts are nouns, not labels: "Marta Reis", not "Author: Marta Reis".
- An event keeps one wording everywhere it appears: "nyc-db-1 is unreachable" in the attention list, a notification and a toast.
- A link or action names where it goes: View server, Open build log.

## Components

Each name is a React component in `ui/src/components`, and the gallery at `/design` (development only, from `ui/src/design/`) shows every one of them in every state. Build screens from nothing but these. If a screen needs something missing here, add it to this file first, then to the components and the gallery.

- Icons come from `ui/src/components/icons.ts`, which maps each meaning to one Lucide glyph; a new meaning gets its line there first.
- Times and durations go through `ui/src/format.ts`, and every moment on screen is a `Time`, which carries the full-date tooltip.
- `Link` goes somewhere; `LinkButton` looks the same and acts in place (Retry now, Show them).

### Buttons: `Button`, `IconButton`, `ButtonGroup`, `Link`

A button's variant says how much it matters on this screen, not what it does.

| Variant | Classes | Use |
|---|---|---|
| Primary | `bg-primary text-on-primary hover:bg-primary-hover active:bg-primary-active` | One per view |
| Secondary | `bg-surface border-control shadow-e1 hover:bg-hover active:bg-hover-active` | Everything else that matters |
| Ghost | `text-muted`, no box at rest, `hover:bg-hover active:bg-hover-active` | Cancel, row actions |
| Danger | The secondary box with `text-error`, `text-error-fg` on hover and press | The trigger of a destructive action |
| Destructive | `bg-destructive text-on-destructive hover:bg-destructive-hover active:bg-destructive-active` | Only the confirm button of a destructive dialog |
| Secondary on a floating layer | No fill, `border-float-control`, `hover:bg-float-hover` | In toasts, menus and dialogs |

Links come in three kinds: a **Link** inside a sentence (`text-fg font-medium`, underlined on hover); a **card link** in card headers (`text-muted`, 14px chevron, `--fg` on hover); and a **fix link** at the top right of a stat past its threshold (`text-fg font-medium`, 14px chevron).

- **Sizes:** small 28 (`h-7 px-2.5`, weight 400, in rows and toolbars); medium 32 (`h-8 px-3`, 500, the default); large 36 (`h-9 px-3.5 text-sm`, 500, first run and empty states); extra large 40 (`h-10 px-4 text-base`, 500, `size="xl"`), only on the auth pages, full width. Padding is tuned per size, not scaled.
- **States:** hover shifts the fill one step. Pressed takes its own fill (`--hover-active`, `--primary-active`, `--destructive-active`) with an inner shadow `inset 0 1px 2px`, black at 12% on light fills, 35% on primary, 30% on destructive. Focus is a 2px `--focus` ring 2px outside, keyboard only. Disabled fades to 45%, drops its shadow and shows `cursor: not-allowed`. A link underlines on hover (1px, 2px offset), takes the same focus ring with a 4px radius, and turns `--subtle` when disabled. In dark, a pressed secondary button's border merges into its fill, on purpose.
- **Icon buttons** are `size-8`, or a `size-7` ghost in table rows, with a 16px `--muted` icon, an `aria-label` and a tooltip. Icons inside non-primary buttons are 16px `--muted`.
- **Split button:** the main action, then a menu of its variants. **Busy:** full strength, a spinner and the verb in -ing ("Deploying"), `aria-busy`, ignoring clicks. Clicks are ignored at once, but the look waits 150ms and then stays at least 400ms, so an action that answers fast never flashes it.
- **The pyramid:** one primary, at the end of the row where the eye stops; secondary beside it, ghost furthest away. Two solid buttons side by side is always wrong.

### Forms: `Field`, `Input`, `PasswordInput`, `Select`, `Textarea`, `CopyField`, `Token`, `Checkbox`, `RadioGroup`, `Switch`, `Disclosure`

Labels sit above fields, always visible. Controls are 32px, the height of a medium button, so a field and its button line up.

- **Field:** label 13/500, 6px gap, the control, then one line in 12px `--muted`: the hint, or the error in its place, never both. Optional fields are marked "(optional)"; required ones carry no mark.
- **Input sizes:** 32px, beside a medium button; 40px with 16px text (`size="lg"`) only on the auth pages, beside the extra large button, where one task gets the room. A Field around a 40px control takes `size="lg"` too: its label is 14/500 and its hint or error 13px, 20px between fields.
- **PasswordInput:** an Input for a password being typed, with a small ghost eye button inside that shows the value and hides it again ("Show password", "Hide password"). A secret that isn't a password, such as a provider's API token, takes the same box in mono, its button named for a value ("Show value", "Hide value").
- **Input states:** placeholder in `--subtle`, an example and never the label. Hover turns the border `--check`, with no fill. Focus shows on the input's own border plus a 1px `--focus` ring, because its box is the target. Error turns the border red, and the message replaces the hint. Disabled fills `--inset` and drops its shadow.
- **Variations on one box:** Select (16px chevron; open, its menu sits at e2 4px below with 32px options, the selected one ticked; an option may carry a one-line `--muted` hint under its label, which makes it 48px, as a role picker that says what each role can do); a Select with a muted prefix ("Sort by") that stands in for a label; a fixed prefix on the page colour (`https://`); a leading icon in `--muted`; a unit suffix in `--muted`; Textarea, mono for code-like input.
- **CopyField:** mono 12 with the copy button inside, filling its column. After a click, for 2 seconds: a check in `--success`, a "Copied" tooltip and an `aria-live` announcement. The inline copy button in tables does the same.
- **Token:** 24px tall, 4px radius, `--line` border, 12px text, a 14px `--muted` leading icon, and a 20px remove button labelled with what it removes. Tokens sit 6px apart.
- **A field with a button:** both 32px, 8px apart. A labelled button never sits inside the box.
- **A picture:** the Avatar at 64, 16px from a secondary button with the upload icon (Upload picture, then Replace picture once there is one) and a ghost Remove after it, named "Remove picture" to screen readers, with the hint (the types and the size limit) or the error 6px under them. The upload button comes first, beside the picture, so it stays put when Remove comes and goes. It is a field, labelled Picture, beside the person's name, since the two are one subject. It saves the moment a file is chosen, or once one that isn't square is cropped, without waiting for the form's Save: the picture changes at once where it shows, and a toast says it is saved. Its buttons are the control, so they sit in the body, as a field's button does. While one request runs, the other button keeps full strength and ignores clicks. Remove asks nothing: uploading again puts one back.
- **Cropping a picture:** a picture that isn't square opens a Dialog, "Crop your picture", before it is sent; one the browser can't read goes as chosen, for the server to answer. The stage is a square the dialog's width (400, or 248 in a 320 window, and shorter to fit a short one), 8px radius on `--inset`, with the picture under a fixed frame 24 in from its edges (16 on a stage under 320). The frame shows the circle an avatar is cut to: a 1px white line at 80%, and the picture outside it under black at 50%, the same on both themes, since it lies on a picture, not on the interface. The picture moves by drag, two fingers and the arrow keys, and zooms by pinch, the wheel, plus and minus, and two ghost icon buttons under the stage (zoom out, zoom in), from its shortest side filling the frame to 8× or 256 of its pixels, whichever comes first; the frame is never left with a gap. It starts on the central square, filling the frame, which is what the server takes from a picture that isn't square. The stage is the dialog's field, so focus starts on it; nothing on it moves on its own. The action is the upload button's own label. While it runs the dialog stays open and holds still; a refusal is an Alert at its top, so trying again keeps the crop. Cancel leaves the picture as it was.
- **Choices:** a checkbox for independent options, a radio for one of a few, a switch for a setting that applies at once. Each takes a hint line when the label is not enough. Unchecked borders and the switch track use `--check`. Disabled, the control fades and the label turns `--subtle`, while the reason keeps `--muted` at full strength. Their focus is the 2px ring 2px outside, round for radios and switches. In a list whose rows each name a setting and its state, the switch (`SwitchControl`) sits at the row's end, where the other rows have their `StatusLabel`; while the change is still under way or has failed, that label comes before the switch, 12px apart.
- **Disclosure:** settings most people leave alone, such as Advanced, folded under a 32px button inside the form: 13/500 `--fg` label after a 14px `--muted` chevron that turns 90° when open (100ms, none with reduced motion), no box, the 2px focus ring with a 4px radius. Open, its fields follow 16px under it, at the form's left edge, never indented. It starts closed unless a field inside it has an error, and it never hides an error: submitting opens it.
- **A composed form:** two columns for short related fields, one for anything long. Actions go in the card footer, primary last, and the footer says what the action costs ("About €15 a month, billed by Hetzner"). Validate on blur, not on every keystroke. Keep the submit button enabled and show errors on submit. Never clear what someone typed after an error.

### Data display: `StatusLabel`, `Badge`, `Meter`, `Sparkline`, `CapacityBar`, `Stat`, `StatRow`, `DataTable`, `Kbd`, `Code`, `CodeBlock`, `Avatar`, `AppLogo`

Operators scan, they do not read. Lead every row with the thing they are looking for, put the second fact under it in `--muted`, and let state be the only colour.

- **StatusLabel:** see Status above.
- **Badge** labels an attribute: an environment, a branch, an expiry. Never a run or server state; that is a `StatusLabel`. Tinted, never solid: environment is an outline with a dot (the dot means environment, nothing else); neutral fills `--inset`; success, warning and error use their tint, line and `-fg` tokens; an icon is 12px.
- **MockedBadge:** the warning-tinted "Mocked" badge, with the tooltip "Made-up data. This isn't built yet." A page under `Mocked` shows it beside its title, after any status; on a built page, each card of made-up data shows it beside the card's title. So sample data is never mistaken for real data. Nothing else uses it.
- **Meter:** 72×4 in tables, 80×4 in a meter row, `--data` on a `--control` track, amber past the threshold (80% by default). With no metrics, an empty track under a dash in `--muted`.
- **Sparkline:** a 1.5px `--data` line over a `--line` baseline, on a fitted domain. A threshold is a dashed `--threshold` rule, labelled, with the line amber above it. `WideSparkline` fills the width of a Stat, averaging a long series down to 120 points so it stays a line. On hover, tap and keyboard focus it answers like a LineChart: a dashed `--threshold` rule and a 3px dot at the nearest point, and a data tooltip with the time over the value. The tooltip opens 8px under the baseline, so the Stat's number and the line stay in view, and never leaves the sparkline's width: on a narrow phone its text wraps. Its time is the span the point stands for: 09:31:40 live, 15:48–16:00 today, Yesterday 15:48–16:00, then Wed 9 Dec, 14:00–16:00. Where a point averages readings whose peak is known, as CPU does, "Peak 33%" follows the value in `--muted`.
- **Stat:** a small label; the large value with its comparison on the same baseline; the period under it. The comparison is `--muted`; when it is a problem only its icon takes the status colour, so the number stays the loudest thing. Past its threshold a stat may add one fix link at its top right. A stat without useful history keeps the label and value, and its second line says what the number covers ("Since 4 Nov", "2 failed").
- **CapacityBar:** an amount against what holds it, filling a Stat's width where a rate has its Sparkline: 8px, `--data` on a `--control` track, amber past the threshold (80% by default). What is promised but not used follows in `--data-quiet`, ended by a 2px `--surface` gap; the Stat's second line says how much.
- **StatRow:** for the side column. 64px rows, 20px sides: a 13px `--muted` label over the 24/28 value, a 148px sparkline right-aligned on a `--line` baseline, `--line` between rows. Summary rows drop the comparison, which lives on the analytics page.
- **DataTable:** a plain table in a card. Status leads when the list is about state. A 36px header in 12px `--muted`; two-line rows of 56px (64 for server rows with meters); numbers right-aligned; secondary columns folded into the second line. Below 640 those columns fold into the title's second line and the title cell takes the room that is left, truncating, so the ⋯ never leaves the card. Full list pages end each row with a 28px ghost ⋯, always visible; summary cards on overview pages leave it out. Hover fills `--row-hover`. Selected fills `--hover` and adds a 2px `--fg` bar on the left, so selection never depends on a shade alone. An unreachable server shows "—" in `--muted` over an empty track in each metric cell, and its status cell is the one place that says why. An empty table shows the `EmptyState` in the card, with no header row.
- **Selection shapes:** a table row gets the `--hover` fill and the 2px bar; an option list the full-width fill; a picker list the inset rounded fill, and a SectionNav the same shape in `--page-hover`. Controls keep their own: a choice card the 2px ink border, a menu a tick (`--float-hover` is only the keyboard or pointer highlight), Segmented the raised segment. There are no others.
- **AppLogo:** an app's mark on a bordered `--surface` tile at e1, 32 or 40px, or 20px with a 4px radius and no shadow inline beside 13px text, in a row or a key-value list. A catalog app shows the logo its entry brings, with the dark one on dark when there is one (`src`, `srcDark`), drawn as an image so nothing in it can run. A logo that is part of deploykit comes from Simple Icons in its own brand colour, or in `--fg` on a theme where that colour is too faint. The logos are their owners' trademarks, shown only to name the app. An app of the team's own shows its first two letters ("St"). A service the team connects, such as a server provider (Hetzner), a Git host (GitHub), storage or chat, or an account a person logs in with (Google), shows its logo on the same tile by the same rules. These colours are identities, not decoration, so they are the one exception to colour meaning state.
- **CodeBlock:** a command or file someone copies whole, such as an install one-liner or cloud-init: mono 12/20 `--fg` on `--inset`, a 1px `--line` border, 6px radius, padded 12 with 40px on the right for CopyField's copy button, which sits 6px in from the top right corner and does the same. Long lines wrap anywhere, so a token is never cut off; past its `maxLines` (8 by default) it scrolls inside the block, and the copy button still copies all of it. It never takes input: a value to type goes in a Textarea.
- **Kbd:** 12px with a 1px `--line` border; a chord is one key (⌘K). **Code:** mono 12 on `--inset`. **Avatar:** a person's picture cropped to the circle, or their initials on `--control` when they have none or it fails to load. 24 or 32 in rows and the header, 64 on their own profile. A picture takes a 1px `--fg` rim at 10% over its edge, as the logo tile takes on dark, so a pale one keeps its edge on either theme, and is the plain `--control` disc while it loads.

### Navigation: `AppHeader`, `ScopeSwitcher`, `NotificationsMenu`, `AccountMenu`, `BackLink`, `Tabs`, `SectionNav`, `Segmented`, `FilterBar`, `Pagination`

Two levels and no sidebar. The header says where you are as a path you can change at each step (team, then site or server); the tabs below it are the places inside that scope.

- **AppHeader:** 56px on `--frame`: the mark, the team, the scope, then search (240px, "Search or jump to", ⌘K), notifications and the account button. Then 44px of tabs. It has no hairline of its own: the page panel's top edge closes it.
- **ScopeSwitcher:** each crumb is a button that opens a menu at e2 to move sideways. The current scope is semibold and the team before it `--muted`. Team-wide pages show only the team crumb; inside a site or server, its mono name is the second crumb. The scope menu has search first, then sites, then servers.
- **NotificationsMenu:** a 360px menu at e2 under the bell, right-aligned to it. An unread dot (6px, `--fg`, ringed in `--frame`) sits on the bell, with no count. Rows are the same events as the attention list, newest first: a status icon, one line, then where and when. Unread rows carry the same dot.
- **AccountMenu:** who you are, the theme as a three-way Segmented (Light, Dark, System), account settings (`/account`), and sign out last. The theme is one choice, the same in the menu and in Appearance.
- **BackLink:** on a detail page reached from a list, 8px above the title: 13px `--muted`, a 14px chevron, `--fg` on hover. The crumbs move between scopes; the back link returns to where you were.
- **Tabs** change place. The active one is `--fg` at 500 with a 2px `--accent` underline, which slides to the new tab when you change place (it takes its first place without moving, and jumps with reduced motion); the others are `--muted` and turn `--fg` on hover (100ms, no underline or fill). Focus is a 32px-tall 2px `--focus` ring reaching 8px past the label, keyboard only.
- **SectionNav:** the sections of one place that has many, rarely visited ones: the team's settings and the account's. A 192px column on the left of the panel's content column, 40px from the page, held in view while the page scrolls; the content beside it runs to the column's right edge, like every page, and its forms keep their own widths. 32px links, 6px radius, a 16px `--subtle` icon and 13px `--muted` label, whose icons sit on the content column's edge so the fill reaches 10px past it. Hover turns the label and icon `--fg` with no fill, so it never looks current; the icon's two-step rise is what makes it read in light. The label holds its 500 width at every state, so nothing moves when the current section changes. The current section takes the inset rounded `--page-hover` fill (the picker's shape, a step stronger because it sits on `--page`, not `--surface`), `--fg` at 500 and `aria-current="page"`; the fill is one shape that slides to the new section when you change it, like the tabs' underline (it takes its first place without moving, and jumps with reduced motion). Icon to label is 6px. A section with an open problem adds the 6px `--error` dot after its label, and names the problem in the link's tooltip and to screen readers. It is not a sidebar for the app: it lives inside one place, under the header, either a team tab (Settings) or the account's page at `/account`, which keeps the team's tabs with none current, since an account belongs to no team. Below 1024 it becomes one row of labels, without icons, above the page, 16px under the tabs, its first label on the page's gutter and the row running to the panel's edges, scrolling sideways under the same fade as the tabs; each link keeps a 44px hit area, and the row starts at its start, scrolling only to bring a hidden current section into view, and then past any item that would be left with less than half of it showing or under the fade. A list that is filtered by it, such as the catalog, leaves the icons out and ends each link with its count in 12px `--muted`.
- **Segmented** filters within a place, with counts ("Healthy 2") and one selected, the raised segment. Ranges use short labels: 1h, 24h, 7d, 30d. Hover turns the label `--fg` with no fill, so it never looks selected. Focus is the 2px ring with a 4px radius.
- **FilterBar:** above a long list, 16px over the table, controls 8px apart: a 280px search, the segmented filter, then selects. At most one control sits on the right, a "Sort by" select or a live-tail switch. In a full bar a range becomes a select ("Last hour"), so the bar stays on one row.
- **Pagination:** every full list ends with a card footer that says how many rows it shows, even when that is all of them ("Showing 1–25 of 218 deployments"). Arrows on the right appear only with more than one page; no page numbers. Streams such as logs load more instead, with a 32px secondary button.

### Overlays: `Menu`, `Tooltip`, data tooltip, `Toast`, `Dialog`, `CommandPalette`

They use `--float`, the floating border and e2 or e3, so they hold their edge on both themes, and they always have a way out: Escape, a click outside, or Cancel.

- **Menu:** e2, 8px radius, 32px items. It lists actions on one thing; destructive items go last, after a separator, in `--error`, turning `--error-fg` when highlighted. A disabled item stays in place in `--subtle` and says why on a second line. While a menu is open, its two or three most frequent actions have single-key shortcuts. The only global shortcut is ⌘K: browsers own most others, ⇧⌘ ones included, so actions live in the palette.
- **Tooltip:** inverted, 12px, e2. It names icon buttons and gives full dates; it never holds actions.
- **Data tooltip:** what one mark in a chart or strip stands for: a day in a `CalendarHeatmap`, a column in a chart, a point on a `Sparkline`, a service in an app's `ServiceMarks`. It is not inverted: `--float` at e2 with the floating border, 6px radius, 12px text, 8px above the ringed mark, or under a sparkline. It opens on hover, tap or focus with no delay, follows the pointer to the nearest mark so gaps never drop it, moves with the arrow keys, says the same in an `aria-live` line, and holds no actions. A short one is two lines, the label `--muted` over the value `--fg` at 500. A rich one, such as a service's, has one fixed width (288px), so moving along the marks swaps its content and nothing jumps, and up to three bands split by `--float-line`: who it is (the mark, the mono name and its `StatusLabel`; under it how it is reached, a domain in mono `--fg` or the role and port; what is wrong first if anything is; then "Used by" and up to three names, "+2" for the rest), its numbers (equal columns, the value 13/500 tabular over a 12px `--muted` noun, a 4px meter on `--float-control` under one with a limit, a problem's count first), and what runs it (image and tag in mono `--muted` on `--float-footer`). A band with nothing to say is left out, so a service known only by name and role is the first band alone.
- **Toast:** bottom right, 12px apart, e2. It confirms something finished or reports something that happened elsewhere, never an error the person must act on in place (that is an Alert). A success toast leaves after 5 seconds; an error one stays until closed.
- **Dialog:** only to confirm a consequence, collect two or three values, or set one by hand before it is sent, such as which square of a picture to keep. e3 over the scrim, 12px radius, the footer on `--float-footer`. The primary action names the consequence, and Cancel is a ghost button to its left. Focus starts on the first field; with no field, on Cancel in destructive dialogs and on the primary action in the rest.
- **Stacked dialog:** a dialog opened while another is open, such as "Confirm it's you" over the form whose request asked for it, stacks on it under the one scrim. The one behind recedes: it scales to 94% and shrinks to the front one's height, a card still, edges and shadow kept, and lifts until 44px of it, its title at 45%, shows above the front one, which sits 12px below centre. Everything under its title fades out in 100ms, before the front one is solid, and back in only once the front one has mostly gone, so neither shows its fields through the other. Escape and a click outside close only the front one, and the one behind comes back as it was.
- **Result dialog:** a dialog whose action made something it must show once, such as an API token's secret, turns into its result in place: the same title area says what was made, a `CopyField` holds the value with a line saying it won't be shown again, and Done is the only button. A click outside doesn't close it, so a stray click can't lose the value; Escape and Done do.
- **Confirming it's you:** a change to what someone logs in with, or a token that outlives the session, needs a session confirmed in the last 15 minutes. The form never asks for the current password itself; when the API refuses a request as unconfirmed, a Dialog opens over whatever sent it, "Confirm it's you", saying how long the confirmation lasts, with the Password field (a hidden username field beside it for password managers) and Confirm. The form that sent the request stays busy behind it. A right password closes it and the request goes again on its own; a wrong one is the field's error, too many tries an Alert at its top. Cancel refuses the request, and the form shows why.
- **Destructive dialog:** type the name to confirm. The red button stays disabled (45%) until the name matches exactly, the one exception to keeping buttons enabled. It is the only solid red button in the product.
- **CommandPalette:** ⌘K, 560px, e3. Results are grouped, actions included. The matched part of each result is `--fg` at 500 and the rest `--muted`, or `--muted-float` on the highlighted row. The footer gives the keys.

### Feedback: `Alert`, `EmptyState`, `Skeleton`, `ConnectionStrip`, `ChangeNotice`, `Progress`, `SegmentedProgress`

Inline in the page for anything that needs a decision; a toast only for news.

- **Alert:** inline, at the top of the region it concerns. A tinted surface with the status colour on the icon and title; the body stays `--fg` so it reads. At most one action, which names where it goes; below 640 it sits under the text, on its edge.
- **EmptyState:** an icon tile, a title, one sentence, then the actions. A first-run empty state teaches and offers one primary action, placed after any secondary one. An empty search result offers a way back ("Clear search").
- **Skeleton:** keeps the layout still while data loads. Show it after 300ms, never for less. Static: no pulse or shimmer.
- **ConnectionStrip:** when live updates stop, say so where the numbers are, keep the last numbers on screen with their "as of" time, and keep trying. For under a minute, a 36px strip under the card header, 20px sides, a pause icon and text in `--muted`, "Retry now" as a Link; it retries on its own at 1, 2, 5 and 10 seconds, then every 30. After 60 seconds it becomes a warning Alert at the top of the page. The numbers stay visible and stop changing; never blank them or show zeros. It clears itself once a message arrives.
- **ChangeNotice:** when the app changes a choice in a card without the person choosing it, such as a size the newly chosen location can't make, it says so under that card's header: ConnectionStrip's 36px strip on `--page`, a 16px `--muted` info icon, one sentence in `--fg` that names what was chosen, what replaced it and why, and at most one `LinkButton` back ("Back to Falkenstein"). `role="status"`. When the change costs more or less, the price difference shows once, beside the primary action, not in the strip. It stays while what the person chose can't be had there, and leaves once they choose in that card or choose a place that has it.
- **Progress:** a bar when the steps are known and many; a segmented bar when they are known and few (one segment each, 4px apart, done in `--data`, the current one partly filled, pending in `--control`); a spinner with the current step when they are not known. Always say what is happening, with a timer for anything over 10 seconds.

## Patterns

The shapes screens repeat, built from the components above.

- **Card:** `--surface`, a 1px `--line` border, 8px radius, e1. With a title it has a 48px header row: a 14/600 title on the left, and a card link or one short fact on the right. Then rows flush to the edges with their own 20px sides and `--line` between, or a body padded 20. An optional footer on `--page`, padded 12 top and bottom and 20 at the sides, holds a 13px `--muted` note on the left and actions on the right. One subject per card: bordered controls may sit in a card, but a container with its own header may not. Labelled buttons go in the footer at the medium size; the header holds at most a link or one small button. A log card may add up to three ghost icon buttons (search, copy, open). Cards are 24px apart, and a two-column page lines up their tops and, where it can, their bottoms.
- **PageHeader and Facts:** on the page colour, not in a card. The title, with a `StatusLabel` beside it for anything with a state (and the `MockedBadge` after it on a mocked page); under it one line of facts split by small dots; actions on the right, secondary then primary then ⋯ last. An app or server with open problems makes that label a `ProblemsStatus`, and its page carries no problem card or banner. At most two labelled actions plus the overflow. On the page of a run in progress, its live action (Cancel) is the only labelled one. Its title also names the browser tab, most specific first and ending in deploykit: "Members · Settings · deploykit", "Plausible · deploykit".
- **LiveSummary:** the top of a site, one card under the page header with columns split by `--line`. Left: "Live since", the live commit title at 16/24 600, then its meta. Then two health facts in their own columns (they stack when narrower). Right: the run in progress as one link to its page (spinner and number, the commit title on one line, the step bar, time so far and time left), or "Last deployed" with its time when nothing is running.
- **AttentionList:** problems that need a person, on the overview. 64px rows: the status icon on the title line, a title that names the thing, one sentence on what it means, the time it started, and one small action that goes to the fix. Worst first (unreachable, failed, warning), then by rank within each, such as the disk that fills soonest, then newest. Only open problems; a fixed one leaves the list. With a `limit` it shows the worst few, and its card header links to all of them.
- **ProblemsStatus:** the open problems of one app or server, behind its status in the page header. The trigger is the `StatusLabel`, then "· 1 problem" or "· 3 problems" in `--muted` and a chevron, 28px tall with the hover fill; with nothing open it is the plain `StatusLabel`. It opens a 560px popover at e2 under the label, aligned to its start, holding the same `AttentionList`, its rows split by `--float-line`. It never opens on its own, and focus stays on the trigger. The page still shows where each problem is (the service map marks the service red), so the header says how many and the popover says what and how to fix it. The team overview keeps its `AttentionList` card, since there the problems are the point of the page.
- **MeterRow:** a server in an 80px row: name and status on the first line, place and three meters on the second, in fixed 80px columns so they line up. When a meter already shows the number, the status says what it means: "Disk almost full", not "Disk 82%".
- **Pipeline:** a run with few, known steps, left to right, with short names (Clone, Build, Activate, Health check). Done steps show their time; the running one shows time against its usual time; waiting steps show only the usual time. Bars fill with `--data`, never green; the check carries success. A failed step keeps its time, fills its bar in `--error` to where it stopped and opens its log; the steps after it say "Not run". A step that passed with warnings keeps its check and adds the warning `StatusLabel`.
- **Timeline:** the same steps top to bottom, when each needs a sentence or holds a log tail. A failed step says what happened and that nothing changed.
- **ServiceStrip:** inside a setup step that installs several things. One 40px cell per service: a status icon, the name in mono and its version, cells split by `--line`, four to a row. Done shows the check, the current one the spinner, waiting ones the hollow ring with the name in `--muted`. A log tail joins its bottom edge.
- **LogFold and LogLines:** mono 12/20 on `--inset`, everywhere a log appears. A log folds by step; the running step stays open and follows new lines, and a failed step opens on its own with the error line on `--error-tint`. Output is `--fg`. `--muted` is for the time column, `$` command lines, lines the tool prints dim (progress, file paths) and deploykit's own status lines. ANSI red becomes `--error-fg` on `--error-tint` for the whole line, ANSI yellow becomes `--warning-fg` text, and every other ANSI colour collapses to `--fg`.
- **LogHistogram:** above the log table, lines per minute for the range: all lines in `--data-quiet` on top and errors in `--error` below, on two baselines so errors never hide in the volume. The peak is labelled.
- **LogTable and LogLevel:** runtime logs in 32px rows, mono 12, newest first. Every level keeps a 14px icon slot so the words line up; Info has no icon, only the slot. A row opens in place with its trace and request. Opening a row pauses the live tail; the switch stays on, and a strip above the rows is the one place that says it is paused and how many lines wait.
- **KeyValueList:** details of one thing. 32px rows, 104px labels in `--muted`, values in `--fg`.
- **ColumnChart and LineChart:** columns in `--data-quiet` so the chart stays quiet, lines in `--data` with `--data-2` for a second series; gridlines `--line`, labels 12px `--muted`. Emphasise one value at most, such as the peak, in `--fg`. Name lines at their ends instead of a legend. A dashed `--threshold` rule marks thresholds, deployments and the hover position. Labels on the plot carry a `--surface` halo so gridlines never cross them. Charts stacked on a page share their gutters, so hour ticks line up. On hover and keyboard focus, a column turns `--data-2` and shows a tooltip at e2, 8px above it; arrow keys move between columns. A line chart's tooltip lists every series, top line first, beside a 3px dot on each line. Every chart has a table for screen readers.
- **CalendarHeatmap:** a daily count over months, such as a team's deployments: a 13px square a day with a 3px gap and a 2px radius, a column a week, Monday on top. It shows as many of the latest weeks as fit its width, the newest on the right. A month is named over the first week whose Monday falls in it, and the opening month when it has three columns before the next name; weekdays on Mon, Wed and Fri; all 12px `--muted`. An empty day is `--line`, and busy days take three shades mixed into `--line` at 36%, 68% and 100%, so each step reads as far as the last: the median busy day tops the first shade and the busiest 15% take the darkest. Mono, the default, mixes `--data`; colour mixes green (600 light, 500 dark) and is only for activity, as Status says. A Less–More legend sits under its right edge, each square with its range in a tooltip; an optional note, such as the total, takes the left of that row from the weekday labels' edge. Days before counting began (a new team) are 1px inset `--line` outlines, so the calendar keeps its shape as the team ages. On hover, tap and keyboard focus, the day takes a 1px `--fg` ring on a 1px `--surface` gap and a tooltip at e2, 8px above the ring, with the day (Mon 9 Nov) and the count in words; the up and down arrows move a day, left and right a week, and a move off the grid stays put. With `href`, a click or Enter opens that day. With nothing yet, the empty days hold the space and one 12px `--muted` line takes the legend's place. Its table for screen readers has a row a week.
- **ServiceMark, ServiceMarks and MarkLegend:** a service of an app as an 8px square: solid `--fg` has a domain, `--data-2` is internal, hollow is a database. ServiceMarks puts an app's in a row, 2px apart, in that order, so a list of apps compares by size; it always has its count in words beside it and a MarkLegend above the list. `NamedServiceMarks` is the same row where each square answers with a data tooltip. In a card that is one link, it sits above the link: a mouse click on a square still opens the card, and a tap shows the tooltip.
- **Catalog:** the categories as a SectionNav with counts and no icons, a 280px search with the MarkLegend at the other end of its row, then tiles three to a row (two under 1280, one under 640). A tile is one link: the 40px AppLogo with the name over its category, the tagline on two lines, then a hairline and what it runs: its NamedServiceMarks with how many services, the memory it recommends, and the databases by name, the one part cut when the tile is narrow. A square's tooltip has the service's name, its role, its line from the catalog and its image's name and version on one line, without the registry and owner. An app's page is the README and what it runs in the main column, then its details (the category a link back to the catalog filtered to it), what it asks for and what to do once it runs in the side one, with Install as the one primary.
- **Connecting outside accounts:** every settings section that does it (Cloud providers, Git) is the same page, from `ConnectionTable`, `ConnectionRow` and `ConnectCard`. The facts count the connections. The table has the connection, when it was connected and ⋯: the 32px AppLogo, then the name in sans, over its provider where the two differ. A connection with a page of its own has its name as the link. A healthy one shows no status, since its date already says it is connected; one that isn't working or finished has its `StatusLabel` in place of the date. Under the table a card offers what can be connected, titled the same whether or not something already is, each with a small secondary Connect. Members see neither that card nor the ⋯.
- **Installing a catalog app:** its own page, back to the app's. The main column holds two cards. First the server, an `OptionTable` with the most free memory first and each server's memory with the app installed (a `StatusLabel`, warning when it falls short of what the app recommends, which is advice and never blocks the choice), and servers whose agent hasn't connected after a band. A server that can't start an app now, such as one still setting up Docker or disconnected, says so in a `StatusLabel` after its size and can still be chosen. Then the name, and beside it each address: a mono host and a 128px port, filled in from the chosen server until the person types over them, the host's hint giving the whole address ("Opens at http://203.0.113.24:8000"), and once under them all that it is plain HTTP. Then the app's other ports, each with TCP or UDP as its unit, a fixed one as plain text in place of the input; what the app asks, each question a `Field` that says when its answer can't be changed later; each group of settings under a `Disclosure` with its count; and the footer counting the secrets made for it, with Cancel and Install. A refusal goes under its field, and one that is no field's in an Alert above the first card; the page moves to the first problem. With no servers, the second card is left out and adding one is the primary, or a member reads that owners and admins add them. The side column repeats what it runs and what to do once it runs.
- **Apps:** the organization's installed apps in one table, problems first, the worst at the top, then by name. The 32px AppLogo, then the name over its first address: a link to the running app with the external arrow, plain text while nothing answers there. The status, with a problem's reason under it in Meta on two lines at most, the server in mono, and when it was installed. A 280px search stands over it from six apps, with no filters. Rows have no ⋯, since an app is stopped and removed on its own page. A server's page has the same table without the server, in a card whose header has the count.
- **An app:** where an install lands, back to the apps. The header names it beside its logo, with its first address, its server and its version, and "Open" and its name as the primary, external, only while it serves. Stop or Start, Change address and, last, Remove are in the ⋯. After a failure that left the version before it running, the address shown and opened is that version's. What is wrong comes first, as an Alert: a failure with what the server said in a `CodeBlock` and Try again, after Change address when a port was taken, a warning when the version before it still runs. The main column holds, while it comes up, a card with its two steps, images then services, the time so far and that the page can be left, with no percentage or usual time; then a 44px row a service, in two bands when a failed version left the one before it running; then the latest log lines, with a Select once there are several services. The side column holds what to do first, its secrets as dots with Show and copy, then the details. Below 1024 the first steps come before everything else once it runs. Removing it asks for its name, with a checkbox for its data, off, whose hint says what is kept or lost.
- **Markdown:** a text someone else wrote, such as a catalog app's README: 13/20 in a column of at most 65 characters, 12px between blocks, every heading a Section title. Links open a new tab, and only web ones are links. HTML shows as it was typed and pictures as their description, since neither is ours.
- **BarList:** a ranked top-N list, largest first, five rows at most. The label in mono 12 `--fg`, the method in `--muted` in a 40px column, the value 13px at the right; a 4px bar under the row, `--data` on `--control`, never a status colour.
- **ShareBar:** one total split into parts. Status colours only for the parts that are problems; keys under it carry the numbers.
- **ChoiceCard:** a radio group where each option needs a sentence and a fact. Selected: an ink border and a filled radio. For two to four choices people know by their logo, such as accounts at providers, a 32px `AppLogo` sits between the radio and the text, 12px apart, the title and line beside it.
- **OptionTable:** one of many options whose numbers are the point, such as a server's size: an option list with columns, flush in its card and one radiogroup however it is banded. A 36px header row in Meta, whose first label may say the order ("Newest server first"); 40px rows with their own 20px sides, the radio, the label at 500 (mono for machine names) with its facts 12px apart in `--muted`, then numbers right-aligned and tabular. The chosen row takes the full-width `--hover` fill and a filled radio; hover is `--row-hover`. Bands, 36px on `--page` with a Group label and one Meta sentence and at most one `LinkButton` at the end, name a group (x86, Arm) or give, once, the reason the rows under them can't be chosen. What can't be chosen goes last: first what is unavailable for now, such as sizes out of stock, as disabled rows with their values, since they come back; then one band naming in mono what is never available there, the one exception to keeping unavailable options as rows. Columns that don't fit below 640px are left out there. While its options load, skeleton rows keep the header row and its labels.
- **Dependent choices:** when each choice limits the next, such as account, then location, then size, each gets its own card, in that order, and a card's title names what it depends on ("Sizes in Falkenstein"). A row that would force a later choice to change says so before the click, last among its facts ("No `cx23`", "`cx23` out of stock"). When it happens anyway, the app picks the nearest option that works and says so with a `ChangeNotice`.
- **Account choice:** one account is a row saying so, with no choice to make; two to four are ChoiceCards with their logos; five or more an `OptionTable` under a 280px search, the five with the newest servers first, the chosen one always among them, then a band "9 more" with "Show all 14". A search that finds nothing is a band offering "Clear search". The provider's name is left out of the rows while every account is at one provider.
- **Overview panel:** on a page that makes something billed, the 400px right column holds what will be made and the one primary, sticky 32px from the top; below 1024px it follows the form. Bands split by `--line`, 16px top and bottom, 12px around the key-value list, whose rows carry their own space: the name `Field` first, typed where it is read; a `KeyValueList` of what will be made, "—" in `--subtle` while unknown; the price as a Metric with its unit and one line on who bills it, and the difference a `ChangeNotice` caused; then the footer with Cancel and the primary. A refusal that is no one field's goes in an Alert at its top. A default name follows the choices until the person types one.
- **SetupSteps:** numbered because the order matters. The current step is open and holds its own controls; done steps swap the number for the check and keep their title in `--fg`; steps still to come are `--muted`.
- **FormSection, OptionList and EnvRow:** long settings forms split into sections, a title and one line of help on the left, controls on the right. Unavailable options stay in the list, disabled, with the reason. Secrets always show as dots: before the first save an eye button reveals the generated value; once saved, a lock replaces it and the value never comes back.
- **PickerList:** choose one thing to work on from a searchable list, such as a repository. 48px rows with a second line, newest push first; the selected row takes the inset rounded `--hover` fill and a tick. An `OptionList` with checkboxes is for picking several settings inside a form.
- **Auth pages:** log in, registration, the first run and approving a device's login, through `AuthLayout` and `AuthForm`. Two halves split by a `--line` hairline. The left half is `--surface`: a 400px column, left-aligned, holding the 44px tile, the 24/32 600 title, an optional 14px `--muted` subtitle, then the form. Its fields and submit button are the 40px sizes, the button full width, and a note under the form offers the other page ("New here? Create an account"). The column's top sits at `max(64px, 50vh − 260px)` on every page, so the logo and title never move between them. The right half, from `lg`, is `--inset` and holds the app wall from the same top line: 14 tiles in a 5×3 grid, real catalog logos with your own app last as one wide tile (its two-letter tile, its name in mono and its branch), then a 16/24 600 caption and a 14px `--muted` line, left-aligned under the grid. At 1440 the caption's last line sits level with the log-in note. The deploykit tile stays the only brand blue; the refusal of an attempt is an Alert above the fields, except an email that already has an account, which is the Email field's error with "Log in" underlined in it.
- **Approving a device's login:** an auth page in two steps, outside the shell. First the Code field, mono, which a link carrying the code skips. Then "Approve this login?", whose subtitle says what the device will be able to do: a `KeyValueList` of the code, to compare with the terminal, the name it calls itself, its address and when it asked, a warning Alert for a link or code someone else sent, Approve as the primary and Refuse, secondary, under it at the same size. The page ends on what was decided, with no way back.
- **LinkRow:** a card of places to go. 44px rows, 20px sides: a 16px `--muted` icon, a 13px `--fg` label, a 14px `--muted` chevron, `--line` between rows. The whole row is the link: `--row-hover` on hover, the 2px focus ring. A row that reports a state takes `status` in place of `icon`, and looks as that `StatusLabel` would: the check with its words in `--muted`, the spinner, or the warning icon. Only its icon takes the colour.

## Terminal

`deployctl` speaks the same language with less: the terminal's own colours, bold and faint. No hex colours, boxes, logos or emoji, so it fits any theme.

- **Colour is one symbol.** Green `✓` for done, red `✗` for failed, amber `!` for a warning. The words beside it are never coloured.
- **Bold is what the person came for,** once or twice a screen: the address to open, the code to compare, the app's name, an error's first line.
- **Faint is what they can skip:** labels, placeholders such as `<name>`, apps that passed, the waiting line. A warning about losing data is never faint.
- **One margin.** Two spaces on the left, a blank line around each block, text wrapped at 80 columns. An address or command is never broken.
- **An error is up to three lines:** what is wrong, what to do about it, then `Run` and a command to copy. What was cleaned up follows, faint. No full stop at the end of a line that stands alone.
- **Waiting is one faint line** with a spinner, the time and how to stop, replaced by its result. Another program's output shows only when it holds the cause of a failure.
- **Stopping on purpose isn't a failure,** so Ctrl-C never gets a cross.
- **Problems last,** nearest the prompt: apps that passed, then those that failed, then the count.
- **A question is one line,** with the answer Enter gives in faint brackets: `Size [cx23]:`. Choices come first, as a numbered table, and take the number or the name. A wrong answer gets an amber line and the question again. Enter never spends money or deletes anything.
- **A list is a table without a header,** one row each, with its state as a symbol before the name.
