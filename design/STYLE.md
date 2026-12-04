# Molo screens: shared brief for every artboard writer

## Product

Molo: your own remote devices on your own server. One owner runs it on a VPS with Docker. Devices stay on all the time (eco mode: no screen and no encoder while nobody watches) or start when needed. Clients: a native iOS/Android app and a browser panel. It is positioned **developer-first**: remote test devices, debugging, and an MCP endpoint for AI agents. People can also use it personally: install any apps, get notifications on their phone, put widgets and shortcuts on the home screen.

Never write "Android", "APK", "emulator", "cloud phone", "Google" or "Play" anywhere in the copy. Say "device", "app", "build", "Device image 16".

**The native mobile app** has none of the risky tools: no fake location, no Frida, no shell, no network rules. Those live only in the browser panel and in MCP. The mobile app forwards real phone inputs only after the user turns them on (camera, mic, location, motion), and shows a visible indicator while they are on.

Example data (fictional; use it consistently):

- Servers: `lab.example.dev` (Hetzner CAX21, 8 GB, arm64) and `home-box` (a home server).
- Devices on `lab.example.dev`:
  - "Pixel-ish 6.1″": eco, online, 2 unread;
  - "Tablet 11″": on-demand, asleep.
- Devices on `home-box`:
  - "Daily": always on, online, 5 unread.
- Apps inside devices (fictional): Greenleaf Market (groceries), Parcelo (deliveries), Chatterly (messenger), Notewise (notes), Test Shop (a dev build).
- AI agent: "Claude via MCP". Running skill: "Greenleaf: activate promos". Its notes:
  - "Opening Greenleaf Market"
  - "Found 7 promotions on Offers tab"
  - "Activating 'Double points on dairy'"
  - "6 of 7 activated, 1 needs a coupon code"
  - "Opening loyalty card to read the barcode"
- Snapshots:
  - "Before update to image 16.2" (pinned, 3.1 GB);
  - daily snapshots, each a few hundred MB unique;
  - storage: 18.4 of 32 GB used on this device's disk; the server disk has 61 GB free.

## Visual system: "Milk & Ink"

A soft, milky, calm look: warm off-white ground, deep ink text, one blueberry accent, and an apricot colour reserved for anything the AI agent does. It is generous with space and has no gradients or emoji.

- Fonts: a Google Fonts link in `<helmet>`: `<link href="https://fonts.googleapis.com/css2?family=Onest:wght@400;500;600;700&family=JetBrains+Mono:wght@400;500&display=swap" rel="stylesheet">`. UI uses `font-family: 'Onest', system-ui, -apple-system, 'Segoe UI', sans-serif`. Code, ids and tokens use `'JetBrains Mono', ui-monospace, monospace`.
- Colours:

| Role | Value |
|---|---|
| ground | `#F6F4EF` |
| surface | `#FFFFFF` |
| surface-2 | `#EFECE5` |
| border | `#E3DFD6` |
| ink | `#1A1A1F` |
| muted text | `#5F5D57` (never lighter) |
| accent (blueberry) | `#3B4FD8`, soft `#E8EBFC`, white text on accent |
| agent (apricot) | `#AE4C0A` for text, icons and borders; soft `#FCEADB`; white text on agent |
| ok | `#0E7A45` on `#E4F5EC` |
| warn | `#8F5C00` on `#FCF1DA` |
| danger | `#BF2D2A` on `#FCEAEA` |
| device stage (around streamed screens) | `#141418`, text `#EDEDEF`; screen well `#1D1D22` |
| paper (behind QR and barcodes, both themes) | `#FFFFFF`, text `#1A1A1F` |

- Dark theme ("Ink & Milk"): the same roles, warm graphite instead of milk. The accent and agent colours get lighter
  so they read on dark, and text on a filled accent or agent background turns dark. Every text pair is at least
  4.5:1; `web/src/lib/theme.test.ts` checks both themes against `web/src/theme.css`.

| Role | Dark value |
|---|---|
| ground | `#151517` |
| surface (cards) | `#1E1E22`; popovers `#232328` |
| surface-2 | `#28282D` |
| border | `#2E2E34`; inputs `#3A3A41` |
| ink | `#EDEBE6` |
| muted text | `#A8A59E` (never darker) |
| accent (blueberry) | `#8C9AFF`, hover `#A9B4FF`, soft `#252B4F`, text on accent `#10143A` |
| agent (apricot) | `#F29A5C`, soft `#3A2618`, text on agent `#1F1006` |
| ok | `#5CC98F` on `#15301F` |
| warn | `#E3B450` on `#332810` |
| danger | `#F47B76` on `#3B1B1B` |
| device stage | `#0C0C0F`, text `#EDEDEF`; screen well `#18181C` |
| floating shadow | `0 12px 40px rgb(0 0 0 / .5)` plus a 1px `rgb(255 255 255 / .06)` ring |

- Theme choice: System (default), Light or Dark, from the button next to *Sign out* in the side nav or
  *Settings → Appearance*. It is stored in the browser (`localStorage.theme`, next-themes); an inline script in
  `web/index.html` applies it before the first paint and sets `color-scheme`. Components never use raw colours:
  every colour is a token from `web/src/theme.css` (`bg-stage-foreground/12` on the stage, not `bg-white/12`).

- Radii: cards 16px, sheets 24px, buttons 12px, pills 999px. Shadow for floating things only (menus, popovers, the sign-in card): `0 1px 2px rgb(26 26 31 / .04), 0 10px 32px rgb(26 26 31 / .10)`. Cards on the page have a 1px `border` and no shadow.
- Corners are a subtle superellipse: every `rounded-*` element except pills and `rounded-none` gets
  `corner-shape: superellipse(1.4)` in browsers that support it (Chromium today) and plain `border-radius`
  elsewhere. Borders, outlines and shadows follow the shape; never fake it with `clip-path` or masks. Opt out with
  `squircle-none`; `squircle` adds it where the radius comes from inline styles, `squircle-strong` is the full
  squircle for icons and app tiles only.
- Type sizes: mobile titles 28px/700; section labels 13px/600 uppercase with `letter-spacing: .06em`, muted; body 16px; meta 13px. Web titles 24px.
- The logo is the wordmark `molo` in Onest 700, lowercase, preceded by a mark: an inline SVG drop-like rounded shape, ink-filled, 20–24px.
- Icons: inline stroke SVG, `stroke-width: 1.75`, round caps, `currentColor`, 20–24px, `aria-hidden="true"`; an icon-only button gets an `aria-label`.
- A streamed device screen is a rounded rectangle (radius 28 on mobile, 20 on web) showing a fictional app drawn with simple shapes and real text. Never draw an OS status bar, nav bar or Google UI inside it.
- Agent activity visuals:
  - apricot touch ripple: a ring plus dot at the tap point;
  - apricot outline around the target element;
  - an apricot "Agent" pill;
  - each note in the feed has a time, a verb-led note, and the action in mono (`tap text="Offers"`).
- Hit targets are at least 44px. Use real `<button>`, `<a href>`, `<input>` + `<label>`. Text contrast is at least 4.5:1.
- Do not draw a fake iOS/Android status bar or a fake keyboard on the mobile artboards. The app's own UI starts at the top with roughly 54px of empty top padding.

## Web panel chrome

Rules for `web/src`; the component conventions are in [`COMPONENTS.md`](COMPONENTS.md).

- Cursors (base rules in `web/src/index.css`, so components rarely set one):
  - `pointer` on everything that acts on click: links, buttons, tabs, menu items, options, switches, checkboxes,
    labels that wrap a control, and cards or rows that open something (make them an `<a>` or `<button>`; a clickable
    `div` gets `data-clickable` and a keyboard handler);
  - `default` on static text, cards and panels; `text` on inputs, textareas, `code`, `pre` and `select-all` ids;
  - `not-allowed` on anything disabled (`:disabled`, `aria-disabled`, `data-disabled`); disabled controls keep their
    pointer events so the cursor shows, and their hover styles are written `not-disabled:hover:`;
  - `grab` on `draggable="true"`/`data-draggable`, `grabbing` while pressed or with `data-dragging`.
- Quiet chrome: one 1px `border` (`#E8E4DC`) separates surfaces; inputs get the slightly stronger `input` colour.
  No shadows on things that sit on the page, no double borders (a bordered card inside a bordered card becomes
  `surface-2` without a border), no dividers where spacing already separates.
- Density: page sections are 24px apart, cards pad 16px on phones and 20px from `sm`, rows are 12px tall-padded.
  Hit targets stay 44px; meta text is 13px. Prefer one line with truncation over wrapping for names and ids (with the
  full text in `title`), wrap for sentences.
- Width: the shell is up to 1680px wide: a 248px sticky side nav (scrolls on its own) and content that fills the
  rest. Card grids use `repeat(auto-fill, minmax(min(300px, 100%), 1fr))` so wide screens get more columns, not
  wider cards; reading text stays under ~70ch.
- Phones (below `md`, 768px): the nav folds into a top bar with the wordmark and a menu button (a dot on it when
  something waits: unread, approvals, a working agent); the menu closes on navigation. Side-by-side layouts wrap
  into one column with `flex-wrap` and `flex-basis`, never fixed widths. The device page hides the nav and gives the
  stage the whole screen.

## Artboard file format (MANDATORY, failures are silent)

Write exactly one file: `design/screens/<Name>.dc.html`.

Skeleton (keep the `support.js` line EXACTLY):

```html
<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<title>Screen name</title>
<script src="./support.js"></script>
</head>
<body>
<x-dc>
<helmet>
<link href="https://fonts.googleapis.com/css2?family=Onest:wght@400;500;600;700&family=JetBrains+Mono:wght@400;500&display=swap" rel="stylesheet">
<style>
body{margin:0}
a{color:#3B4FD8}a:hover{color:#2A3BB0}
</style>
</helmet>
<div style="width: 390px; height: 844px; ...root...; font-family: 'Onest', system-ui, sans-serif; color: #1A1A1F; background: #F6F4EF">
...
</div>
</x-dc>
<script type="text/x-dc" data-dc-script data-props='{"$preview":{"width":390,"height":844}}'>
class Component extends DCLogic {
renderVals() {
return {};
}
}
</script>
</body>
</html>
```

Rules:

- Close every non-void element and quote every attribute.
- All styling is inline `style="…"`. `<helmet><style>` holds only `body{margin:0}` and the `a`/`a:hover` colours.
- Lay out with flex/grid plus `gap`.
- No `<iframe>`, no emoji, no `data:` URIs, no external images; draw with divs and inline SVG.
- `{{hole}}` is only a dotted lookup into `renderVals()`, never an expression.
- Copy is literal markup, not props.
- `<sc-for list="{{items}}" as="item" hint-placeholder-count="3">` is allowed for repeated rows; build the data in `renderVals()`.
- Interactivity is optional: `onClick="{{ fn }}"` with `fn` from `renderVals()` and state via `this.setState`. Keep it simple.
- No `window.*`, no DOM APIs, no global key handlers. The script is classic JS, `class Component extends DCLogic`.
- Mobile artboards: the root is FIXED at 390×844, with `overflow: hidden`.
- Web artboards are PAGES:
  - root has no px width: `min-height: 1000px; width: 100%; box-sizing: border-box`;
  - inner container is `max-width: 1440px`;
  - side nav + content is a `flex-wrap: wrap` row, content `flex: 999 1 560px; min-width: 0`, nav `flex: 1 1 220px`;
  - grids use `repeat(auto-fit, minmax(min(280px, 100%), 1fr))`;
  - `$preview` is `{"width":1440,"height":1000}`.
- Before finishing, re-read your file once and fix any unclosed tag, unquoted attribute, expression inside `{{ }}`, or missing `support.js` line.
