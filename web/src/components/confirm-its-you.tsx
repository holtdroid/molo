import { useMutation } from "@tanstack/react-query"
import { FingerprintIcon } from "lucide-react"
import { useState } from "react"
import { api, ApiError } from "@/api"
import { passkeysSupported, signInWithPasskey } from "@/api/passkeys"
import { useAuth } from "@/api/queries"
import { icon, Muted, tap } from "@/components/kit"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { errorMessage } from "@/lib/errors"

export const needsRecentSignIn = (error: Error) =>
  error instanceof ApiError && (error.status === 401 || error.status === 403)

export function ConfirmItsYou({ purpose, onConfirmed }: { purpose: string; onConfirmed: () => void }) {
  const auth = useAuth().data
  const [password, setPassword] = useState("")
  const passkey = useMutation({ mutationFn: signInWithPasskey, onSuccess: onConfirmed })
  const byPassword = useMutation({ mutationFn: () => api.signInPassword(password), onSuccess: onConfirmed })
  const error = passkey.error ?? byPassword.error
  return (
    <div className="flex flex-col gap-3 rounded-xl bg-surface-2 p-4">
      <span className="font-medium">Confirm it's you to {purpose}</span>
      <div className="flex flex-wrap items-end gap-2">
        {auth?.passkeys && passkeysSupported() && (
          <Button className={tap} disabled={passkey.isPending} onClick={() => passkey.mutate()}>
            <FingerprintIcon {...icon} />
            Use a passkey
          </Button>
        )}
        {auth?.passwordSet && (
          <form
            className="flex flex-wrap items-end gap-2"
            onSubmit={(e) => {
              e.preventDefault()
              byPassword.mutate()
            }}
          >
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="confirm-pw">Password</Label>
              <Input
                id="confirm-pw"
                type="password"
                autoComplete="current-password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                className="h-11 w-56 rounded-xl bg-card"
              />
            </div>
            <Button type="submit" variant="outline" className={tap} disabled={password === "" || byPassword.isPending}>
              Confirm
            </Button>
          </form>
        )}
      </div>
      {error && (
        <Muted role="alert" className="text-danger">
          {errorMessage(error)}
        </Muted>
      )}
    </div>
  )
}
