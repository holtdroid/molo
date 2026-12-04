import { XIcon } from "lucide-react"
import { useId, useState } from "react"
import type { AppBlocks, Device } from "@/api/types"
import { useAppBlocks, useSetAppBlocks } from "@/api/queries"
import { icon, Mono, Muted, tap } from "@/components/kit"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Switch } from "@/components/ui/switch"
import { addPackage, categories, categoryInfo, packageProblem, removePackage, setCategory } from "@/lib/app-blocks"
import { errorMessage } from "@/lib/errors"

function PackageList({
  title,
  list,
  blocks,
  onChange,
  disabled,
}: {
  title: string
  list: "blocked" | "allowed"
  blocks: AppBlocks
  onChange: (b: AppBlocks) => void
  disabled: boolean
}) {
  const inputId = useId()
  const [pkg, setPkg] = useState("")
  const [problem, setProblem] = useState<string | null>(null)
  return (
    <div className="flex flex-col gap-1.5">
      <Label htmlFor={inputId}>{title}</Label>
      {blocks[list].length > 0 && (
        <ul className="m-0 flex list-none flex-wrap gap-1.5 p-0">
          {blocks[list].map((p) => (
            <li key={p} className="flex items-center gap-1 rounded-full bg-surface-2 py-0.5 pr-0.5 pl-3">
              <Mono className="text-[13px]">{p}</Mono>
              <Button
                variant="ghost"
                size="icon"
                className="size-8 rounded-full"
                aria-label={`Remove ${p}`}
                disabled={disabled}
                onClick={() => onChange(removePackage(blocks, list, p))}
              >
                <XIcon className="size-4" {...icon} />
              </Button>
            </li>
          ))}
        </ul>
      )}
      <form
        className="flex flex-wrap gap-2"
        onSubmit={(e) => {
          e.preventDefault()
          const p = packageProblem(pkg, blocks)
          setProblem(p)
          if (p) return
          onChange(addPackage(blocks, list, pkg))
          setPkg("")
        }}
      >
        <Input
          id={inputId}
          value={pkg}
          onChange={(e) => setPkg(e.target.value)}
          placeholder="com.example.app"
          aria-invalid={problem ? true : undefined}
          className="h-11 min-w-0 flex-1 rounded-xl font-mono"
        />
        <Button type="submit" variant="outline" className={tap} disabled={disabled || !pkg.trim()}>
          Add
        </Button>
      </form>
      {problem && <span className="text-[13px] text-danger">{problem}</span>}
    </div>
  )
}

export function AppBlocksPanel({ device }: { device: Device }) {
  const query = useAppBlocks(device.id)
  const save = useSetAppBlocks(device.id)
  const blocks = query.data
  if (!blocks) {
    return query.isError ? (
      <Muted role="alert" className="text-danger">
        {errorMessage(query.error)}
      </Muted>
    ) : null
  }
  const change = (b: AppBlocks) => save.mutate(b)
  return (
    <section aria-labelledby="app-blocks-label" className="flex flex-col gap-3 border-t border-border pt-4">
      <div className="flex flex-col gap-1">
        <h3 id="app-blocks-label" className="m-0 text-[17px] font-semibold">
          Apps agents can&apos;t use
        </h3>
        <Muted>
          While one of these is open, agents and scripts can&apos;t tap or type, and they see a placeholder instead of
          the screen. They can still go home.
        </Muted>
      </div>
      {categories.map((c) => (
        <Label key={c} className="flex min-h-11 items-center justify-between gap-3 font-normal">
          <span className="flex flex-col">
            <span className="text-[15px] font-semibold">{categoryInfo[c].label}</span>
            <span className="text-[13px] text-muted-foreground">{categoryInfo[c].hint}</span>
          </span>
          <Switch
            checked={blocks.categories.includes(c)}
            disabled={save.isPending}
            onCheckedChange={(on) => change(setCategory(blocks, c, on))}
          />
        </Label>
      ))}
      <PackageList title="Also block" list="blocked" blocks={blocks} onChange={change} disabled={save.isPending} />
      <PackageList
        title="Let agents use anyway"
        list="allowed"
        blocks={blocks}
        onChange={change}
        disabled={save.isPending}
      />
      {save.isError && (
        <Muted role="alert" className="text-danger">
          {errorMessage(save.error)}
        </Muted>
      )}
    </section>
  )
}
