import { useMutation, useQueryClient } from "@tanstack/react-query"
import { Navigate, useLocation, useNavigate } from "@tanstack/react-router"
import { FingerprintIcon } from "lucide-react"
import { useState } from "react"
import { api } from "@/api"
import { addPasskey, passkeysSupported } from "@/api/passkeys"
import { keys, useAuth } from "@/api/queries"
import { AuthLayout } from "@/components/auth-layout"
import { icon, Muted, tap } from "@/components/kit"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Separator } from "@/components/ui/separator"
import { linkToken } from "@/lib/link-token"
import { defaultPasskeyName } from "@/lib/passkey-name"
import { passwordProblem } from "@/lib/password"
import { cn } from "@/lib/utils"
import { errorMessage } from "@/lib/errors"

export type LinkKind = "setup" | "recover"

const copy: Record<LinkKind, { title: string; subtitle: string }> = {
  setup: {
    title: "Set up Molo",
    subtitle: "You're the owner of this server. Add a passkey or choose a password to start.",
  },
  recover: {
    title: "Get back in",
    subtitle: "Add a new passkey or set a new password. Other sessions get signed out.",
  },
}

function useFinish() {
  const navigate = useNavigate()
  const qc = useQueryClient()
  return async () => {
    await qc.invalidateQueries({ queryKey: keys.auth })
    await navigate({ to: "/devices", hash: "" })
  }
}

function PasskeyStep() {
  const finish = useFinish()
  const add = useMutation({ mutationFn: () => addPasskey(defaultPasskeyName()), onSuccess: finish })
  return (
    <AuthLayout title="Add a passkey" subtitle="Sign in with your fingerprint, face or security key next time.">
      <Button className={cn(tap, "w-full")} disabled={add.isPending} onClick={() => add.mutate()}>
        <FingerprintIcon {...icon} />
        Add a passkey
      </Button>
      <Button variant="ghost" className={cn(tap, "w-full")} onClick={() => void finish()}>
        Skip for now
      </Button>
      {add.isError && (
        <Muted role="alert" className="text-center text-danger">
          {errorMessage(add.error)}
        </Muted>
      )}
    </AuthLayout>
  )
}

export function SetupPage({ kind }: { kind: LinkKind }) {
  const auth = useAuth()
  const token = linkToken(useLocation({ select: (l) => l.hash }))
  const finish = useFinish()
  const [password, setPassword] = useState("")
  const [confirm, setConfirm] = useState("")
  const [step, setStep] = useState<"start" | "passkey">("start")
  const viaPassword = useMutation({
    mutationFn: () => api.setup({ token: token ?? "", password }),
    onSuccess: () => (passkeysSupported() ? setStep("passkey") : void finish()),
  })
  const viaPasskey = useMutation({
    mutationFn: () => addPasskey(defaultPasskeyName(), token),
    onSuccess: finish,
  })

  if (step === "passkey") return <PasskeyStep />
  if (kind === "setup" && auth.data && !auth.data.setupRequired) return <Navigate to="/devices" />

  const problem = passwordProblem(password, confirm)
  const error = viaPassword.error ?? viaPasskey.error
  return (
    <AuthLayout title={copy[kind].title} subtitle={copy[kind].subtitle}>
      {!token && (
        <Muted role="alert" className="text-center text-warn">
          {kind === "setup"
            ? "Open the setup link the server printed on its first start."
            : "Open the recovery link from molo owner recover."}
        </Muted>
      )}
      {passkeysSupported() && (
        <>
          <Button
            className={cn(tap, "w-full")}
            disabled={!token || viaPasskey.isPending}
            onClick={() => viaPasskey.mutate()}
          >
            <FingerprintIcon {...icon} />
            Create a passkey
          </Button>
          <div className="flex items-center gap-3 text-[13px] text-muted-foreground">
            <Separator className="flex-1" />
            or set a password
            <Separator className="flex-1" />
          </div>
        </>
      )}
      <form
        className="flex flex-col gap-3"
        onSubmit={(e) => {
          e.preventDefault()
          if (!problem) viaPassword.mutate()
        }}
      >
        <div className="flex flex-col gap-1.5">
          <Label htmlFor="new-password">Password</Label>
          <Input
            id="new-password"
            type="password"
            autoComplete="new-password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            className="h-11 rounded-xl"
          />
        </div>
        <div className="flex flex-col gap-1.5">
          <Label htmlFor="confirm-password">Repeat password</Label>
          <Input
            id="confirm-password"
            type="password"
            autoComplete="new-password"
            value={confirm}
            onChange={(e) => setConfirm(e.target.value)}
            className="h-11 rounded-xl"
          />
        </div>
        {password !== "" && problem && <Muted>{problem}</Muted>}
        <Button
          type="submit"
          variant="outline"
          className={cn(tap, "w-full")}
          disabled={!token || problem !== null || viaPassword.isPending}
        >
          Continue with a password
        </Button>
      </form>
      {error && (
        <Muted role="alert" className="text-center text-danger">
          {errorMessage(error)}
        </Muted>
      )}
    </AuthLayout>
  )
}
