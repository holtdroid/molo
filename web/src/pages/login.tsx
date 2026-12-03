import { useMutation, useQueryClient } from "@tanstack/react-query"
import { Navigate } from "@tanstack/react-router"
import { FingerprintIcon } from "lucide-react"
import { useState } from "react"
import { api } from "@/api"
import { passkeysSupported, signInWithPasskey } from "@/api/passkeys"
import { keys, useAuth } from "@/api/queries"
import { AuthLayout } from "@/components/auth-layout"
import { icon, Muted, tap } from "@/components/kit"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Separator } from "@/components/ui/separator"
import { cn } from "@/lib/utils"
import { errorMessage } from "@/lib/errors"

export function LoginPage() {
  const auth = useAuth()
  const qc = useQueryClient()
  const [password, setPassword] = useState("")
  const done = () => qc.invalidateQueries({ queryKey: keys.auth })
  const passkey = useMutation({ mutationFn: signInWithPasskey, onSuccess: done })
  const byPassword = useMutation({ mutationFn: (p: string) => api.signInPassword(p), onSuccess: done })

  if (auth.data?.setupRequired) return <Navigate to="/setup" />
  if (auth.data?.signedIn) return <Navigate to="/devices" />

  const error = passkey.error ?? byPassword.error
  return (
    <AuthLayout title="Welcome back" subtitle="Sign in to your Molo server">
      {auth.data?.passkeys !== false && passkeysSupported() && (
        <Button className={cn(tap, "w-full")} disabled={passkey.isPending} onClick={() => passkey.mutate()}>
          <FingerprintIcon {...icon} />
          Sign in with a passkey
        </Button>
      )}
      <div className="flex items-center gap-3 text-[13px] text-muted-foreground">
        <Separator className="flex-1" />
        or use the password
        <Separator className="flex-1" />
      </div>
      <form
        className="flex flex-col gap-3"
        onSubmit={(e) => {
          e.preventDefault()
          byPassword.mutate(password)
        }}
      >
        <div className="flex flex-col gap-1.5">
          <Label htmlFor="password">Password</Label>
          <Input
            id="password"
            type="password"
            autoComplete="current-password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            className="h-11 rounded-xl"
          />
        </div>
        <Button
          type="submit"
          variant="outline"
          className={cn(tap, "w-full")}
          disabled={password === "" || byPassword.isPending}
        >
          Sign in
        </Button>
      </form>
      {error && (
        <Muted role="alert" className="text-center text-danger">
          {errorMessage(error)}
        </Muted>
      )}
      <Muted className="text-center">Locked out? Run molo owner recover on the server.</Muted>
    </AuthLayout>
  )
}
