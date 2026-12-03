import type { MascotPose } from "@/lib/support-card"
import { cn } from "@/lib/utils"

export type MoloPose = MascotPose | "sad" | "sleepy"

type MoloProps = {
  pose?: MoloPose
  size?: number
  muted?: boolean
  className?: string
  title?: string
}

const INK = "var(--foreground)"

function Face({ pose }: { pose: MoloPose }) {
  const eyes =
    pose === "sleepy" ? (
      <>
        <path d="M47 84q5 4 10 0" stroke={INK} strokeWidth="3" strokeLinecap="round" fill="none" />
        <path d="M73 84q5 4 10 0" stroke={INK} strokeWidth="3" strokeLinecap="round" fill="none" />
      </>
    ) : pose === "sad" ? (
      <>
        <path d="M44 76l8 4" stroke={INK} strokeWidth="3" strokeLinecap="round" />
        <path d="M86 76l-8 4" stroke={INK} strokeWidth="3" strokeLinecap="round" />
        <circle cx="52" cy="86" r="3.6" fill={INK} />
        <circle cx="78" cy="86" r="3.6" fill={INK} />
      </>
    ) : pose === "tired" ? (
      <>
        <path d="M46 84h12" stroke={INK} strokeWidth="3" strokeLinecap="round" />
        <path d="M72 84h12" stroke={INK} strokeWidth="3" strokeLinecap="round" />
      </>
    ) : (
      <>
        <circle cx="52" cy="84" r="4" fill={INK} />
        <circle cx="78" cy="84" r="4" fill={INK} />
      </>
    )
  const mouth =
    pose === "sad" || pose === "tired" ? (
      <path d="M58 99q7-5 14 0" fill="none" stroke={INK} strokeWidth="3" strokeLinecap="round" />
    ) : pose === "sleepy" ? (
      <ellipse cx="65" cy="98" rx="3.5" ry="2.5" fill={INK} />
    ) : (
      <path d="M58 95c3 4 11 4 14 0" fill="none" stroke={INK} strokeWidth="3" strokeLinecap="round" />
    )
  return (
    <>
      {eyes}
      <ellipse cx="44" cy="96" rx="6" ry="3.5" fill="var(--blush)" />
      <ellipse cx="86" cy="96" rx="6" ry="3.5" fill="var(--blush)" />
      {mouth}
    </>
  )
}

function Prop({ pose }: { pose: MoloPose }) {
  switch (pose) {
    case "heart":
      return (
        <>
          <path d="M100 104c6-2 10-6 12-11" fill="none" stroke={INK} strokeWidth="3" strokeLinecap="round" />
          <path
            d="M116 92s-9-5.5-9-11.5a4.8 4.8 0 0 1 9-2.3 4.8 4.8 0 0 1 9 2.3c0 6-9 11.5-9 11.5Z"
            fill="var(--danger)"
            stroke={INK}
            strokeWidth="2"
            strokeLinejoin="round"
          />
        </>
      )
    case "wave":
      return <path d="M101 100c8-4 13-12 14-22" fill="none" stroke={INK} strokeWidth="3" strokeLinecap="round" />
    case "cheer":
      return (
        <>
          <path d="M101 100c8-4 13-12 14-22" fill="none" stroke={INK} strokeWidth="3" strokeLinecap="round" />
          <path d="M29 100c-8-4-13-12-14-22" fill="none" stroke={INK} strokeWidth="3" strokeLinecap="round" />
        </>
      )
    case "proud":
      return (
        <path
          d="M112 58l3 6 6.5 1-4.7 4.6 1.1 6.4-5.9-3.1-5.9 3.1 1.1-6.4-4.7-4.6 6.5-1Z"
          fill="var(--warn-soft)"
          stroke="var(--warn)"
          strokeWidth="1.75"
          strokeLinejoin="round"
        />
      )
    case "tired":
      return (
        <path
          d="M92 70c0 0-4 5-4 7.5a4 4 0 0 0 8 0C96 75 92 70 92 70Z"
          fill="var(--primary-soft)"
          stroke="var(--primary)"
          strokeWidth="1.75"
          strokeLinejoin="round"
        />
      )
    case "sad":
      return (
        <path
          d="M92 82c0 0-4 5-4 7.5a4 4 0 0 0 8 0C96 87 92 82 92 82Z"
          fill="var(--primary-soft)"
          stroke="var(--primary)"
          strokeWidth="1.75"
          strokeLinejoin="round"
        />
      )
    case "cake":
      return (
        <>
          <rect x="98" y="104" width="24" height="14" rx="3" fill="var(--agent-soft)" stroke={INK} strokeWidth="2" />
          <path d="M98 110h24" stroke={INK} strokeWidth="2" />
          <path d="M110 96v8" stroke={INK} strokeWidth="2" strokeLinecap="round" />
          <path d="M110 90c-2 2-2 4 0 5 2-1 2-3 0-5Z" fill="var(--agent)" />
        </>
      )
    case "sleepy":
      return (
        <path
          d="M104 50h10l-10 12h10"
          fill="none"
          stroke="var(--muted-foreground)"
          strokeWidth="2.5"
          strokeLinecap="round"
          strokeLinejoin="round"
        />
      )
  }
}

export function Molo({ pose = "wave", size = 132, muted = false, className, title }: MoloProps) {
  return (
    <svg
      width={size}
      height={(size * 140) / 132}
      viewBox="0 0 132 140"
      role={title ? "img" : undefined}
      aria-hidden={title ? undefined : true}
      aria-label={title}
      className={cn("shrink-0", muted && "opacity-60 grayscale", className)}
    >
      <ellipse cx="64" cy="131" rx="38" ry="5" fill="var(--surface-2)" />
      <path
        d="M64 10C64 10 22 58 22 86a42 42 0 0 0 84 0C106 58 64 10 64 10Z"
        fill="var(--surface)"
        stroke={INK}
        strokeWidth="3"
        strokeLinejoin="round"
      />
      <path d="M44 74c-3 7-3 15 0 22" fill="none" stroke="var(--surface-2)" strokeWidth="5" strokeLinecap="round" />
      <Face pose={pose} />
      <Prop pose={pose} />
    </svg>
  )
}

export function MoloMark({ size = 22, className }: { size?: number; className?: string }) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" aria-hidden="true" className={cn("shrink-0", className)}>
      <path d="M12 2.5C12 2.5 4.5 10.2 4.5 15a7.5 7.5 0 0 0 15 0C19.5 10.2 12 2.5 12 2.5Z" fill="currentColor" />
    </svg>
  )
}

export function Wordmark({ className }: { className?: string }) {
  return (
    <span className={cn("inline-flex items-center gap-2.5 text-foreground", className)}>
      <MoloMark />
      <span className="text-[22px] font-bold tracking-[-0.02em]">molo</span>
    </span>
  )
}
