import { Navigate } from "@tanstack/react-router"
import type { ReactNode } from "react"
import { useAuth } from "@/api/queries"
import { MoloMark } from "@/components/molo"

export function AuthGate({ children }: { children: ReactNode }) {
  const auth = useAuth()
  if (auth.isPending) {
    return (
      <div className="flex min-h-screen items-center justify-center text-muted-foreground" aria-busy="true">
        <MoloMark size={32} className="animate-pulse" />
      </div>
    )
  }
  if (auth.isError) {
    return (
      <div role="alert" className="flex min-h-screen items-center justify-center p-6 text-danger">
        Couldn't reach the Molo server: {auth.error.message}
      </div>
    )
  }
  if (auth.data.setupRequired) return <Navigate to="/setup" />
  if (!auth.data.signedIn) return <Navigate to="/login" />
  return <>{children}</>
}
