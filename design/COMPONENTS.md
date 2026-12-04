# Web panel components

How the web panel (`web/src`) is put together. Read it with [`STYLE.md`](STYLE.md) before adding or changing a
component.

## Motion

`motion` (motion.dev, `motion/react`) with the shared primitives in `web/src/components/motion`. Import from
`@/components/motion`; never hand-roll durations or springs.

Timing (`tokens.ts`):

| Token | Value | Use |
|---|---|---|
| `duration.instant` | 80 ms | hover and press feedback |
| `duration.fast` | 140 ms | fades, exits |
| `duration.base` | 180 ms | route enter |
| `spring.ui` | 280 ms, no bounce | layout, indicators, height (the default of `MotionProvider`) |
| `spring.snappy` | 200 ms, no bounce | ticking values |
| `spring.pop` | 300 ms, slight bounce | badges appearing |
| `stagger(i, n)` | 30 ms a step, 150 ms in total at most | only when several items arrive at once |

Rules: nothing animates on the first paint of data (every presence uses `initial={false}`); chrome never bounces;
exits are faster than enters; animate `opacity` and `transform`, and height only through `Collapse`/`AutoHeight`.
`MotionProvider` (in `main.tsx`) sets `reducedMotion="user"`, so with *reduce motion* on, transforms and layout
animations are skipped and only opacity is kept. Smooth scrolling is CSS (`scroll-behavior: smooth` on `html` when
motion is allowed, `scroll-smooth` on a scroll container); wheel scrolling is never taken over.

| Primitive | When |
|---|---|
| `Presence` + `PresenceItem` (or `presenceItem` spread on any `motion.*` element) | lists whose items are added, removed or reordered: devices, feeds, notifications. The parent needs `relative` (exits pop out of the flow). |
| `IndicatorGroup` + `Indicator` | the active background or underline that slides between nav items, tabs and segments. Render `Indicator` inside the active item only; the item is `relative isolate`. `Tabs` in `ui/tabs.tsx` does this already. |
| `Crossfade stateKey` | swapping loading → content → empty → error in place; both states share one grid cell, so nothing below jumps. Wrap in `AutoHeight` when the heights differ a lot. |
| `AutoHeight` | a block whose content height changes (a form that grows an error, a tab body). |
| `Collapse open` | show and hide a block (inline forms, details). Put padding on a child, not on `Collapse`. |
| `Tick value` | a number or short text that changes in place (counts, sizes, percentages); slides up when it grows. |
| `Pop show` | badges and dots that appear and disappear. Toasts keep sonner's own animation. |
| `RouteTransition routeKey` | the app shell's page enter (a short fade and rise, no exit). `routeKey()` keeps master–detail pages (`/skills/*`, `/tasks/*`) on one key so picking an item doesn't replay it. |

## Shapes

`web/src/theme.css` gives every element with a `rounded-*` class (except `rounded-full` and `rounded-none`) a
superellipse corner, `corner-shape: superellipse(var(--squircle, 1.4))`, as progressive enhancement over its
`border-radius`. Nothing to add on cards, buttons, inputs, menus or device frames. Utilities:

| Utility | Use |
|---|---|
| `squircle` | radius set by `style` or a non-`rounded-*` class |
| `squircle-strong` | full squircle (app icons, tiles) |
| `squircle-none` | a plain circular arc (rare: shapes that must line up with a circle) |
| `[--squircle:1.2]` | tune the curve on one subtree |

Keep the radius scale from `STYLE.md` (buttons 12, cards 16, stage 20, sheets 24). Never clip with `clip-path` or
masks: borders, focus rings and shadows must keep working.
