import type { CSSProperties, ReactNode } from "react"
import type { CodeAsset, WidgetView } from "@/api/types"
import { cn } from "@/lib/utils"
import {
  bars,
  blockType,
  CHART_W,
  chartHeight,
  chartView,
  deltaTone,
  hasLegend,
  items,
  linePoints,
  parseMarkdown,
  pct,
  progressView,
  str,
  num,
  clamp01,
  updatedText,
  walletView,
  widgetButtons,
  validIcon,
  type Block,
  type Data,
  type Icon,
  type Span,
  type Tone,
  type WalletSpec,
  type WidgetSpec,
} from "@/lib/widgets"

export type Assets = {
  codes: Record<string, CodeAsset>
  icons: Record<string, string>
  appIconUrl?: (pkg: string) => string
}

export type Actions = {
  onButton?: (index: number) => void
  busy?: boolean
}

const toneClass: Record<Exclude<Tone, "">, string> = {
  muted: "text-muted-foreground",
  accent: "text-primary",
  agent: "text-agent",
  ok: "text-ok",
  warn: "text-warn",
  danger: "text-danger",
}

const tone = (t: Tone | undefined) => (t ? toneClass[t] : undefined)

const palette = {
  "--accent": "var(--primary)",
  "--ink": "var(--foreground)",
  "--muted": "var(--muted-foreground)",
} as CSSProperties
const onAccent = {
  "--accent": "var(--primary-foreground)",
  "--ink": "var(--primary-foreground)",
  "--muted": "color-mix(in oklab, var(--primary-foreground) 80%, var(--primary))",
} as CSSProperties

export function IconView({ icon, assets, large }: { icon?: Icon; assets: Assets; large?: boolean }) {
  if (!icon || !validIcon(icon)) return null
  const box = cn(
    "inline-flex flex-none [&_img]:size-full [&_img]:rounded-md [&_svg]:size-full",
    large ? "size-12" : "size-6",
  )
  if (icon.icon) {
    const svg = assets.icons[icon.icon]
    if (!svg) return <span className={cn(box, "rounded-md bg-surface-2")} aria-hidden="true" />
    return <span className={box} aria-hidden="true" dangerouslySetInnerHTML={{ __html: svg }} />
  }
  const url = icon.app ? assets.appIconUrl?.(icon.app) : undefined
  if (url) {
    return (
      <span className={box}>
        <img src={url} alt="" loading="lazy" />
      </span>
    )
  }
  return <span className={cn(box, "rounded-md bg-surface-2")} aria-hidden="true" />
}

function Spans({ spans }: { spans: Span[] }) {
  return (
    <>
      {spans.map((s, i) =>
        s.bold ? (
          <strong key={i}>{s.text}</strong>
        ) : s.italic ? (
          <em key={i}>{s.text}</em>
        ) : s.code ? (
          <code key={i} className="rounded-md bg-surface-2 px-1 py-px font-mono text-[13px]">
            {s.text}
          </code>
        ) : (
          <span key={i}>{s.text}</span>
        ),
      )}
    </>
  )
}

function Bar({ frac }: { frac: number }) {
  return (
    <div className="mt-1.5 h-2 overflow-hidden rounded-full bg-surface-2">
      <i className="block h-full rounded-full bg-primary" style={{ width: pct(frac) }} />
    </div>
  )
}

export function CodeView({
  asset,
  text,
  number,
  caption,
  large,
}: {
  asset?: CodeAsset
  text: string
  number?: string
  caption?: string
  large?: boolean
}) {
  const failed = asset ? !asset.svg : text === ""
  return (
    <div className="flex flex-col items-center gap-1.5">
      {asset?.svg ? (
        <div
          className={cn(
            "bg-paper [&_svg]:block [&_svg]:h-auto [&_svg]:max-w-full",
            large && "w-full [&_svg]:w-full [&_svg[preserveAspectRatio=none]]:h-40",
          )}
          role="img"
          aria-label={caption || number || "code"}
          dangerouslySetInnerHTML={{ __html: asset.svg }}
        />
      ) : failed ? (
        <div className="rounded-xl bg-danger-soft px-3 py-2 text-[13px] text-danger">
          {asset?.error || "Code unavailable"}
        </div>
      ) : null}
      {number ? (
        <div className={cn("font-semibold tracking-[0.08em]", large ? "font-mono text-[22px]" : "text-[15px]")}>
          {number}
        </div>
      ) : null}
      {caption ? <div className="text-[13px] text-muted-foreground">{caption}</div> : null}
    </div>
  )
}

function ChartBlock({ data, chart }: { data: Data; chart: Extract<Block, { chart: unknown }>["chart"] }) {
  const c = chartView(data, chart)
  const h = chartHeight(c.kind)
  return (
    <div>
      <svg
        viewBox={`0 0 ${CHART_W.toFixed(2)} ${h.toFixed(2)}`}
        preserveAspectRatio="none"
        aria-hidden="true"
        className={cn("block w-full", c.kind === "spark" ? "h-8" : "h-24")}
      >
        {c.kind !== "spark" ? (
          <line
            x1="0"
            y1={(h - 0.5).toFixed(2)}
            x2={CHART_W.toFixed(2)}
            y2={(h - 0.5).toFixed(2)}
            stroke="var(--border)"
            strokeWidth="1"
            vectorEffect="non-scaling-stroke"
          />
        ) : null}
        {c.kind === "bar"
          ? bars(c).map((r, i) => (
              <rect
                key={i}
                x={r.x.toFixed(2)}
                y={r.y.toFixed(2)}
                width={r.w.toFixed(2)}
                height={r.h.toFixed(2)}
                rx="2"
                fill={r.color}
              />
            ))
          : c.series.map((s, i) =>
              s.points.length === 0 ? null : (
                <polyline
                  key={i}
                  points={linePoints(c, s.points)}
                  fill="none"
                  stroke={s.color}
                  strokeWidth="2"
                  strokeLinecap="round"
                  strokeLinejoin="round"
                  vectorEffect="non-scaling-stroke"
                />
              ),
            )}
      </svg>
      {hasLegend(c) ? (
        <div className="mt-1 flex gap-3 text-[13px] text-muted-foreground">
          {c.series.map((s, i) => (
            <span key={i}>
              <i className="mr-1 inline-block size-2 rounded-full" style={{ background: s.color }} />
              {s.name}
            </span>
          ))}
        </div>
      ) : null}
    </div>
  )
}

function BlockView({
  block,
  path,
  data,
  assets,
  buttons,
  actions,
}: {
  block: Block
  path: string
  data: Data
  assets: Assets
  buttons: Record<string, number>
  actions: Actions
}): ReactNode {
  switch (blockType(block)) {
    case "text": {
      const b = (block as Extract<Block, { text: unknown }>).text
      return (
        <div className={cn("text-[15px] leading-[21px]", tone(b.tone))}>
          {parseMarkdown(str(data, b.md)).map((l, i) =>
            l.gap ? (
              <div key={i} className="h-2" />
            ) : l.bullet ? (
              <ul key={i} className="m-0 list-disc pl-[18px]">
                <li>
                  <Spans spans={l.spans} />
                </li>
              </ul>
            ) : l.heading ? (
              <h2 key={i} className="m-0 text-[15px] font-semibold">
                <Spans spans={l.spans} />
              </h2>
            ) : (
              <p key={i} className="m-0">
                <Spans spans={l.spans} />
              </p>
            ),
          )}
        </div>
      )
    }
    case "stat": {
      const b = (block as Extract<Block, { stat: unknown }>).stat
      const delta = b.delta === undefined ? "" : str(data, b.delta)
      return (
        <div>
          <div className="text-[13px] text-muted-foreground">{b.label}</div>
          <div className="text-[28px] leading-[34px] font-bold">
            {str(data, b.value)}
            {b.unit ? <span className="ml-1 text-[15px] font-normal text-muted-foreground">{b.unit}</span> : null}
          </div>
          {delta ? <div className={cn("text-[13px]", tone(deltaTone(delta)))}>{delta}</div> : null}
        </div>
      )
    }
    case "progress": {
      const b = (block as Extract<Block, { progress: unknown }>).progress
      const p = progressView(data, b)
      return (
        <div>
          <div className="flex justify-between gap-2 text-[15px]">
            <span>{b.label}</span>
            <span className="text-[13px] text-muted-foreground">{p.text}</span>
          </div>
          <Bar frac={p.frac} />
        </div>
      )
    }
    case "tier": {
      const b = (block as Extract<Block, { tier: unknown }>).tier
      const next = b.next === undefined ? "" : str(data, b.next)
      const frac = b.progress === undefined ? undefined : num(data, b.progress)
      return (
        <div>
          <div className="flex flex-wrap items-center gap-2">
            <span className="rounded-full bg-primary-soft px-3 py-[3px] text-[15px] font-semibold text-primary">
              {str(data, b.name)}
            </span>
            {next ? <span className="text-[13px] text-muted-foreground">Next: {next}</span> : null}
          </div>
          {frac === undefined ? null : <Bar frac={clamp01(frac)} />}
        </div>
      )
    }
    case "list": {
      const b = (block as Extract<Block, { list: unknown }>).list
      return (
        <ul className="m-0 list-none p-0">
          {items(data, b.items, b.max).map((it, i) => (
            <li key={i} className="flex min-h-11 items-center gap-3 border-t border-border py-1 first:border-t-0">
              {it.icon ? <IconView icon={it.icon} assets={assets} /> : null}
              <div className="min-w-0 flex-1">
                <div className="text-[15px]">{it.title}</div>
                {it.subtitle ? <div className="text-[13px] text-muted-foreground">{it.subtitle}</div> : null}
              </div>
              {it.trailing ? <div className="text-[15px] font-semibold">{it.trailing}</div> : null}
            </li>
          ))}
        </ul>
      )
    }
    case "chart":
      return <ChartBlock data={data} chart={(block as Extract<Block, { chart: unknown }>).chart} />
    case "code": {
      const b = (block as Extract<Block, { code: unknown }>).code
      return (
        <CodeView
          asset={assets.codes[path]}
          text={str(data, b.text)}
          number={b.number === undefined ? undefined : str(data, b.number)}
          caption={b.caption}
        />
      )
    }
    case "image": {
      const ic = (block as Extract<Block, { image: unknown }>).image
      return <IconView icon={ic} assets={assets} large />
    }
    case "button": {
      const b = (block as Extract<Block, { button: unknown }>).button
      const index = buttons[path] ?? -1
      return (
        <button
          type="button"
          disabled={!actions.onButton || actions.busy}
          onClick={() => index >= 0 && actions.onButton?.(index)}
          className="flex min-h-11 w-full items-center justify-center rounded-xl bg-primary px-4 text-[15px] font-semibold text-primary-foreground enabled:hover:bg-primary-hover disabled:opacity-100"
        >
          {b.label}
        </button>
      )
    }
    case "row": {
      const b = (block as Extract<Block, { row: unknown }>).row
      return (
        <div className="flex gap-3 [&>*]:min-w-0 [&>*]:flex-[1_1_0]">
          {b.blocks.map((rb, j) =>
            "row" in rb ? null : (
              <div key={j}>
                <BlockView
                  block={rb}
                  path={`${path}.${j}`}
                  data={data}
                  assets={assets}
                  buttons={buttons}
                  actions={actions}
                />
              </div>
            ),
          )}
        </div>
      )
    }
    case "divider":
      return <hr className="m-0 border-0 border-t border-border" />
    case "updated":
      return (
        <div className="text-[13px] text-muted-foreground">
          {updatedText(data, (block as Extract<Block, { updated: unknown }>).updated)}
        </div>
      )
  }
  return null
}

const noActions: Actions = {}

const sizes = { s: "max-w-[240px]", m: "max-w-[360px]", l: "max-w-[560px]" }

export function WidgetCard({
  spec,
  data,
  assets,
  actions = noActions,
  className,
  headerAction,
}: {
  spec: WidgetSpec
  data: Data
  assets: Assets
  actions?: Actions
  className?: string
  headerAction?: ReactNode
}) {
  const buttons = Object.fromEntries(widgetButtons(spec).map((b, i) => [b.path, i]))
  return (
    <article
      style={palette}
      className={cn(
        "flex w-full flex-col gap-3 rounded-2xl border border-border bg-surface p-4 [overflow-wrap:anywhere]",
        sizes[spec.size] ?? sizes.m,
        className,
      )}
    >
      <header className="flex items-center gap-3">
        <IconView icon={spec.icon} assets={assets} />
        <div className="min-w-0 flex-1">
          <h3 className="m-0 text-[17px] leading-[22px] font-semibold">{spec.title}</h3>
          {spec.description ? (
            <p className="mt-0.5 mb-0 text-[13px] text-muted-foreground">{spec.description}</p>
          ) : null}
        </div>
        {headerAction}
      </header>
      {spec.blocks.map((b, i) => (
        <BlockView
          key={i}
          block={b}
          path={`blocks.${i}`}
          data={data}
          assets={assets}
          buttons={buttons}
          actions={actions}
        />
      ))}
    </article>
  )
}

export function WalletFace({
  spec,
  data,
  assets,
  large,
}: {
  spec: WalletSpec
  data: Data
  assets: Assets
  large?: boolean
}) {
  const v = walletView(spec, data)
  return (
    <section
      style={onAccent}
      className="flex flex-col gap-3 rounded-2xl bg-primary p-4 text-primary-foreground [overflow-wrap:anywhere]"
    >
      <header className="flex items-center gap-3">
        <IconView icon={spec.icon} assets={assets} />
        <h3 className="m-0 text-[17px] leading-[22px] font-semibold text-primary-foreground">{v.program}</h3>
      </header>
      {v.balance ? (
        <div>
          <div className="text-[13px] text-primary-soft">Balance</div>
          <div className="text-[28px] leading-[34px] font-bold">{v.balance}</div>
        </div>
      ) : null}
      {v.tier || v.fields.length > 0 ? (
        <div className="flex flex-wrap gap-x-6 gap-y-3 text-[15px]">
          {v.tier ? (
            <span className="self-start rounded-full bg-primary-foreground px-3 py-[3px] font-semibold text-primary">
              {v.tier}
            </span>
          ) : null}
          {v.fields.map((f) => (
            <div key={f.label}>
              <div className="text-[13px] text-primary-soft">{f.label}</div>
              <div>{f.value}</div>
            </div>
          ))}
        </div>
      ) : null}
      {spec.code ? (
        <div className="rounded-xl bg-paper p-3 text-paper-foreground">
          <CodeView asset={assets.codes.code} text={str(data, spec.code.text)} large={large} />
        </div>
      ) : null}
      {v.number ? <div className="font-mono text-[15px] tracking-[0.08em]">{v.number}</div> : null}
    </section>
  )
}

export function viewAssets(v: WidgetView, appIconUrl?: (pkg: string) => string): Assets {
  return { codes: v.codes, icons: v.icons, appIconUrl }
}
