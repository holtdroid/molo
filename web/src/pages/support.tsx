import { Link } from "@tanstack/react-router"
import { BugIcon, ExternalLinkIcon, LanguagesIcon, MessageCircleHeartIcon, StarIcon } from "lucide-react"
import { useState } from "react"
import type { SupportView } from "@/api/types"
import { useSupport } from "@/api/queries"
import { icon, Muted, Panel, Pill, QueryView, SectionLabel, tap } from "@/components/kit"
import { Molo } from "@/components/molo"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { formatDate, shortId } from "@/lib/format"
import { MIN_TIP, supportLink, validTip, type SupportKind } from "@/lib/support-link"
import { cn } from "@/lib/utils"

export type SupportSearch = { from?: number }

export function validateSupportSearch(search: Record<string, unknown>): SupportSearch {
  const from = Number(search.from)
  return Number.isInteger(from) && from >= 1 && from <= 12 ? { from } : {}
}

const intro =
  "Every feature, every device, every push notification — free, and it's staying that way. No trials, no “Pro”, no fine print."
const story =
  "Molo is built by one human and a worrying amount of milk. If it saves you time, you can buy Molo a glass, or keep the fridge stocked every month. We'd be insanely grateful. And if not — that's completely fine, Molo still loves you (◕‿◕)"

function Amounts({
  label,
  values,
  suffix,
  value,
  onChange,
  custom,
}: {
  label: string
  values: number[]
  suffix: string
  value: number | "custom"
  onChange: (v: number | "custom") => void
  custom: boolean
}) {
  const base = "min-h-11 rounded-xl border px-4 text-[15px] font-semibold"
  return (
    <div role="group" aria-label={label} className="flex flex-wrap gap-2">
      {values.map((v) => (
        <button
          key={v}
          type="button"
          aria-pressed={value === v}
          onClick={() => onChange(v)}
          className={cn(base, value === v ? "border-primary bg-primary-soft text-primary" : "border-border bg-card")}
        >
          ${v}
          {suffix}
        </button>
      ))}
      {custom && (
        <button
          type="button"
          aria-pressed={value === "custom"}
          onClick={() => onChange("custom")}
          className={cn(
            base,
            value === "custom" ? "border-primary bg-primary-soft text-primary" : "border-border bg-card",
          )}
        >
          Custom
        </button>
      )}
    </div>
  )
}

function Option({ view, kind, from }: { view: SupportView; kind: SupportKind; from?: number }) {
  const values = kind === "tip" ? view.tips : view.monthly
  const [choice, setChoice] = useState<number | "custom">(values[0] ?? MIN_TIP)
  const [custom, setCustom] = useState(String(MIN_TIP + 1))
  const amount = choice === "custom" ? Number(custom) : choice
  const ok = kind === "monthly" || validTip(amount)
  const href = supportLink({ siteUrl: view.siteUrl, id: view.id, kind, amount, from })
  const tip = kind === "tip"
  return (
    <Panel className="flex flex-col gap-4 p-6">
      <div className="flex flex-col gap-1">
        <h2 className="m-0 text-lg font-semibold">{tip ? "Glass of milk" : "Dairy subscription"}</h2>
        <Muted className="text-[15px]">{tip ? "One-time tip" : "Monthly, cancel anytime"}</Muted>
      </div>
      <Amounts
        label={tip ? "Tip amount" : "Monthly amount"}
        values={values}
        suffix={tip ? "" : " / mo"}
        value={choice}
        onChange={setChoice}
        custom={tip}
      />
      {tip && choice === "custom" && (
        <div className="flex flex-col gap-1.5">
          <Label htmlFor="tip-custom">Your amount, USD</Label>
          <Input
            id="tip-custom"
            type="number"
            min={MIN_TIP}
            step={1}
            value={custom}
            onChange={(e) => setCustom(e.target.value)}
            aria-invalid={!ok}
            className="h-11 w-40 rounded-xl"
          />
          <Muted>At least ${MIN_TIP}: below that the payment fee eats almost everything.</Muted>
        </div>
      )}
      <Muted>
        {tip
          ? "Unlocks the Glass of milk achievement. Bigger tips do not unlock bigger trophies."
          : "Unlocks the Dairy subscription achievements, one step every few months."}
      </Muted>
      <Button asChild className={cn(tap, "self-start", !ok && "pointer-events-none opacity-50")}>
        <a href={href} target="_blank" rel="noopener" aria-disabled={!ok}>
          {tip ? "Buy Molo a glass" : "Start a dairy subscription"}
          <ExternalLinkIcon {...icon} />
        </a>
      </Button>
    </Panel>
  )
}

function OtherWays() {
  const ways = [
    { label: "Star the repository", hint: "Free, takes one click, makes our week.", Icon: StarIcon },
    { label: "Report a bug", hint: "A good bug report is a gift. Truly.", Icon: BugIcon },
    { label: "Translate", hint: "Help Molo speak your language.", Icon: LanguagesIcon },
    { label: "Tell a friend", hint: "The one who keeps asking about test devices.", Icon: MessageCircleHeartIcon },
  ]
  return (
    <section aria-labelledby="other-title" className="flex flex-col gap-3">
      <SectionLabel id="other-title">Other ways to help</SectionLabel>
      <ul className="m-0 grid list-none grid-cols-[repeat(auto-fit,minmax(min(220px,100%),1fr))] gap-3 p-0">
        {ways.map(({ label, hint, Icon }) => (
          <li key={label} className="flex gap-3 rounded-2xl border border-border bg-card p-4">
            <Icon className="mt-0.5 size-5 flex-none text-primary" {...icon} />
            <span className="flex flex-col gap-0.5">
              <span className="font-medium">{label}</span>
              <span className="text-[13px] text-muted-foreground">{hint}</span>
            </span>
          </li>
        ))}
      </ul>
    </section>
  )
}

function Full({ view, from }: { view: SupportView; from?: number }) {
  const status = view.status
  const supporter = status !== undefined && (status.subscription === "active" || status.oneTimeAt !== undefined)
  return (
    <>
      <header className="flex flex-wrap items-center gap-6">
        <Molo pose={supporter ? "cheer" : "heart"} size={132} />
        <div className="flex max-w-[64ch] min-w-0 flex-1 flex-col gap-2">
          <span className="text-[13px] font-semibold tracking-[0.06em] text-muted-foreground uppercase">Support</span>
          <h1 className="m-0 text-2xl font-bold">
            {supporter ? "Thank you! Molo is doing a happy wiggle." : "Molo is free. Like, actually free."}
          </h1>
          <p className="m-0 text-[15px]">{intro}</p>
          <p className="m-0 text-[15px] text-muted-foreground">{story}</p>
        </div>
      </header>
      <section
        aria-label="Ways to support"
        className="grid grid-cols-[repeat(auto-fit,minmax(min(320px,100%),1fr))] gap-4"
      >
        <Option view={view} kind="tip" from={from} />
        <Option view={view} kind="monthly" from={from} />
      </section>
      <Muted>
        An achievement on your Achievements page and our endless gratitude. That's it. Nothing gets unlocked, because
        nothing is locked. Checkout opens on the Molo website
        {view.id && (
          <>
            ; only your public Molo ID{" "}
            <span title={view.id} className="font-mono">
              {shortId(view.id)}
            </span>{" "}
            goes with it so the achievement finds you
          </>
        )}
        . Prefer GitHub Sponsors?{" "}
        <a href={view.sponsorsUrl} target="_blank" rel="noopener">
          Sponsor on GitHub
        </a>
      </Muted>
      {status && (
        <section aria-labelledby="your-support" className="flex flex-col gap-3">
          <div className="flex items-center justify-between">
            <SectionLabel id="your-support">Your support</SectionLabel>
            <Link to="/achievements" className="text-[15px] font-medium">
              All achievements
            </Link>
          </div>
          <div className="grid grid-cols-[repeat(auto-fit,minmax(min(280px,100%),1fr))] gap-3">
            <Panel className="flex items-center justify-between gap-3 p-4">
              <span className="font-medium">Glass of milk</span>
              {status.oneTimeAt ? <Pill tone="ok">Unlocked {formatDate(status.oneTimeAt)}</Pill> : <Pill>Not yet</Pill>}
            </Panel>
            <Panel className="flex items-center justify-between gap-3 p-4">
              <span className="font-medium">Dairy subscription</span>
              {status.subscription === "active" ? (
                <Pill tone="ok">
                  {status.months} {status.months === 1 ? "month" : "months"} · active
                </Pill>
              ) : status.subscription === "inactive" ? (
                <Pill>Inactive</Pill>
              ) : (
                <Pill>Not active</Pill>
              )}
            </Panel>
          </div>
          {status.subscription !== null && (
            <a href={view.siteUrl} target="_blank" rel="noopener" className="self-start text-[15px] font-medium">
              Manage subscription
            </a>
          )}
        </section>
      )}
      <OtherWays />
    </>
  )
}

function Abstract({ view }: { view: SupportView }) {
  const site = new URL(view.siteUrl)
  return (
    <>
      <header className="flex flex-col gap-1">
        <h1 className="m-0 text-2xl font-bold">Support</h1>
        <Muted className="text-[15px]">Entirely optional. Nothing here is required, unlocked or nagged about.</Muted>
      </header>
      <section aria-labelledby="free-title" className="flex flex-wrap items-center gap-6">
        <Molo pose="heart" size={120} />
        <div className="flex max-w-[64ch] min-w-0 flex-1 flex-col gap-2">
          <h2 id="free-title" className="m-0 text-xl font-semibold">
            Molo is free. Like, actually free.
          </h2>
          <p className="m-0 text-[15px]">{intro}</p>
          <p className="m-0 text-[15px] text-muted-foreground">{story}</p>
        </div>
      </section>
      <Panel aria-labelledby="support-title" role="region" className="flex flex-col gap-3 p-6">
        <h2 id="support-title" className="m-0 text-lg font-semibold">
          Want to support the project?
        </h2>
        <p className="m-0 text-[15px]">
          Visit{" "}
          <span className="font-mono">
            {site.host}
            {site.pathname}
          </span>{" "}
          for a one-time tip or a monthly thank-you.
        </p>
        <Button asChild className={cn(tap, "self-start")}>
          <a href={view.siteUrl} target="_blank" rel="noopener">
            Support Molo on our website
            <ExternalLinkIcon {...icon} />
            <span className="sr-only">(opens an external site)</span>
          </a>
        </Button>
        {view.reason === "hub-unreachable" ? (
          <Muted>Couldn't reach Molo Hub, prices may be on the website.</Muted>
        ) : (
          <Muted>
            {view.reason === "integrations-off"
              ? "This server has third-party integrations turned off, so nothing about it is shared."
              : "Achievements are paused on this server, so nothing about it is shared."}
          </Muted>
        )}
      </Panel>
      <OtherWays />
    </>
  )
}

export function SupportPage({ from }: SupportSearch) {
  const support = useSupport()
  return (
    <div className="flex max-w-[1040px] flex-col gap-7">
      <QueryView query={support}>
        {(view) => (view.mode === "full" ? <Full view={view} from={from} /> : <Abstract view={view} />)}
      </QueryView>
    </div>
  )
}
