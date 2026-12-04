import type { Meta, StoryObj } from "@storybook/react-vite"
import { useId } from "react"
import { Checkbox } from "@/components/ui/checkbox"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group"
import { Switch } from "@/components/ui/switch"
import { Textarea } from "@/components/ui/textarea"
import { Narrow, Stack, many, text } from "../sample"

const meta = { title: "UI/Form controls", component: Input } satisfies Meta<typeof Input>
export default meta
type Story = StoryObj<typeof meta>

function Field({ label, children }: { label: string; children: (id: string) => React.ReactNode }) {
  const id = useId()
  return (
    <div className="flex w-full flex-col gap-1.5">
      <Label htmlFor={id}>{label}</Label>
      {children(id)}
    </div>
  )
}

export const Inputs: Story = {
  render: () => (
    <Narrow>
      <Field label="Device name">{(id) => <Input id={id} placeholder="Daily" />}</Field>
      <Field label="Filled">{(id) => <Input id={id} defaultValue={text.name} />}</Field>
      <Field label={text.long}>{(id) => <Input id={id} defaultValue={text.word} />}</Field>
      <Field label="Disabled">{(id) => <Input id={id} disabled defaultValue="Set by environment" />}</Field>
      <Field label="Invalid">{(id) => <Input id={id} aria-invalid defaultValue="no spaces allowed" />}</Field>
      <Field label="Empty label">{(id) => <Input id={id} defaultValue="" />}</Field>
    </Narrow>
  ),
}

export const Textareas: Story = {
  render: () => (
    <Narrow>
      <Field label="Note">{(id) => <Textarea id={id} placeholder="What should the agent do?" />}</Field>
      <Field label="Long">{(id) => <Textarea id={id} defaultValue={`${text.long}\n${text.word}`} />}</Field>
      <Field label="Disabled">{(id) => <Textarea id={id} disabled defaultValue={text.short} />}</Field>
    </Narrow>
  ),
}

function Toggle({
  kind,
  label,
  checked,
  disabled,
}: {
  kind: "checkbox" | "switch"
  label: string
  checked?: boolean
  disabled?: boolean
}) {
  const id = useId()
  return (
    <div className="flex min-w-0 items-center gap-2">
      {kind === "checkbox" ? (
        <Checkbox id={id} defaultChecked={checked} disabled={disabled} />
      ) : (
        <Switch id={id} defaultChecked={checked} disabled={disabled} />
      )}
      <Label htmlFor={id} className="min-w-0 leading-snug [overflow-wrap:anywhere]">
        {label}
      </Label>
    </div>
  )
}

export const Toggles: Story = {
  render: () => (
    <Narrow>
      {(["checkbox", "switch"] as const).map((k) => (
        <Stack key={k}>
          <Toggle kind={k} label="Keep awake" />
          <Toggle kind={k} label="Checked" checked />
          <Toggle kind={k} label="Disabled" disabled />
          <Toggle kind={k} label={text.long} checked />
          <Toggle kind={k} label="" />
        </Stack>
      ))}
    </Narrow>
  ),
}

export const Radios: Story = {
  render: () => (
    <Narrow>
      <RadioGroup defaultValue="eco">
        {[
          ["eco", "Eco: no screen while nobody watches"],
          ["always", "Always on"],
          ["demand", text.long],
          ["off", "Disabled"],
        ].map(([v, l]) => (
          <div key={v} className="flex items-center gap-2">
            <RadioGroupItem id={`r-${v}`} value={v ?? ""} disabled={v === "off"} />
            <Label htmlFor={`r-${v}`} className="min-w-0 leading-snug [overflow-wrap:anywhere]">
              {l}
            </Label>
          </div>
        ))}
      </RadioGroup>
    </Narrow>
  ),
}

export const ManyRadios: Story = {
  render: () => (
    <RadioGroup defaultValue="o3" className="max-w-sm">
      {many(14, (i) => (
        <div key={i} className="flex items-center gap-2">
          <RadioGroupItem id={`m-${i}`} value={`o${i}`} />
          <Label htmlFor={`m-${i}`}>Option {i + 1}</Label>
        </div>
      ))}
    </RadioGroup>
  ),
}
