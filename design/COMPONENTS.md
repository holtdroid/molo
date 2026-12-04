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

## Dumb components and containers

- Presentational components (`components/ui`, `components/kit.tsx`, `components/motion`, and every new component)
  take plain props and callbacks. No `useQuery`/`useMutation`, no router hooks, no `fetch`, no `localStorage`
  inside them. Links are passed in as elements or `href`s, actions as `onX` callbacks.
- Pages (`pages/*`) and small container hooks or wrappers next to the component (like `useThemeChoice`) fetch, mutate and route, then render dumb components. When splitting a big page, move
  the markup into a dumb component first and keep the hooks in the page.
- Types come from `@/api/types`; story data from `@/api/fixtures` (`createFixtureApi()`, used through Storybook
  `loaders`), never the network.
- Text is unpredictable: every flex child that holds text gets `min-w-0`. Names, ids and labels truncate on one
  line (`truncate` plus `title` with the full text); sentences, notes and errors wrap (`[overflow-wrap:anywhere]`
  for ids and URLs that have no spaces). `Pill` truncates string children by itself; `Button` labels that can be
  long go in `<span className="truncate">`.
- Empty and failed states use `Empty` and `LoadError` from the kit; `QueryView` covers loading → error → data.

## Cursors

Base rules in `web/src/index.css` give `pointer` to links, buttons, tabs, menu items, options, switches and
labels that wrap a control; `text` to inputs, textareas and code; `not-allowed` to anything disabled;
`grab`/`grabbing` to `draggable="true"`/`data-draggable`/`data-dragging`; `default` everywhere else. So:

- make clickable things real `<a>`/`<button>` and the cursor follows; a clickable `div` needs `data-clickable`,
  `role`, `tabIndex` and a key handler;
- don't use `pointer-events-none` to disable a control (the `not-allowed` cursor disappears); write hover styles as
  `not-disabled:hover:`;
- don't set `cursor-*` classes unless a component is an exception to these rules.

## Stories

Storybook 11 (`@storybook/react-vite`) in `web/.storybook`, stories in `web/src/stories` (`ui/`, `kit/`,
`motion.stories.tsx`), shared samples in `stories/sample.tsx`. `make storybook` serves it on :6006;
`make build-storybook` builds it headlessly and is part of `make check`. The toolbar switches light and dark.
`stories/coverage.test.ts` fails when a `components/ui` file or a kit export has no story.

Checklist for every component's stories:

- [ ] default, with realistic data from the fixtures;
- [ ] very long text and an unbroken id (`text.long`, `text.word`) in a narrow frame (`<Narrow>`): it truncates
      with a `title` or wraps, never overflows;
- [ ] very short and empty text;
- [ ] many items (`many(40, …)`) and zero items (an `Empty` state);
- [ ] loading (skeleton) and error (`LoadError`) where the component shows data;
- [ ] disabled and invalid states for controls;
- [ ] checked in both themes from the toolbar.

Verification stays the maintainer's way: `tsc`, oxlint, oxfmt, `bun test` and `make check`; nobody needs to open
Storybook to merge.
