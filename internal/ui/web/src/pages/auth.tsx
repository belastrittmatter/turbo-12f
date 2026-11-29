import { ArrowLeft, Crown, EnvelopeSimple, GithubLogo, Key, PaperPlaneTilt, ShieldCheck, UserPlus, WarningCircle } from "@phosphor-icons/react"
import { useEffect, useState, type FormEvent } from "react"
import { Navigate, useNavigate, useSearchParams } from "react-router"

import { api } from "@/api/client"
import { AuthLayout } from "@/components/auth-layout"
import { Alert, AlertDescription } from "@/components/optics/alert"
import { Button, buttonVariants } from "@/components/optics/button"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import { Spinner } from "@/components/optics/spinner"
import { githubOutcome, githubSignInUrl } from "@/lib/github-signin"
import { useApp } from "@/lib/store"
import { cn } from "@/lib/utils"

function Problem({ message }: { message: string }) {
  return (
    <Alert variant="destructive" className="mt-5">
      <WarningCircle aria-hidden />
      <AlertDescription>{message}</AlertDescription>
    </Alert>
  )
}

function Waiting({ email, code, notice, onEnded }: { email: string; code: string; notice?: string; onEnded: () => void }) {
  const setSession = useApp((s) => s.setSession)
  const [error, setError] = useState("")
  const [working, setWorking] = useState(false)

  useEffect(() => {
    const ctl = new AbortController()
    const timer = setInterval(() => {
      api.session(ctl.signal).then(
        (next) => {
          if (JSON.stringify(next) === JSON.stringify(useApp.getState().session)) return
          if (!next.signedIn && !next.pending) onEnded()
          setSession(next)
        },
        () => {},
      )
    }, 3000)
    return () => {
      clearInterval(timer)
      ctl.abort()
    }
  }, [setSession, onEnded])

  const cancel = async () => {
    setWorking(true)
    setError("")
    try {
      await api.post("/api/signup/cancel")
      setSession(await api.session())
    } catch (err) {
      setError(err instanceof Error ? err.message : "The request could not be withdrawn.")
      setWorking(false)
    }
  }

  return (
    <AuthLayout title="Waiting for an Operator">
      {error && <Problem message={error} />}
      {notice && (
        <p role="status" className="text-muted-foreground mt-3 text-sm text-pretty">
          {notice}
        </p>
      )}
      <p className="text-muted-foreground mt-2 text-sm text-pretty">
        You asked for access as <span className="text-foreground font-medium break-all">{email}</span>. An Operator lets you in here in the app.
      </p>
      <div className="mt-8 border-y py-5">
        <p className="text-muted-foreground text-sm">Your check code</p>
        <p className="mt-1 font-mono text-4xl font-semibold tracking-[0.3em] tabular-nums">{code}</p>
        <p className="mt-3 text-sm text-pretty">Tell an Operator this code. They check that it matches before they let you in.</p>
      </div>
      <p role="status" className="text-muted-foreground mt-5 flex items-center gap-2 text-sm">
        <Spinner size="size-4" /> This page opens the factory as soon as you are let in.
      </p>
      <Button variant="ghost" size="lg" className="mt-6 -ml-4 h-9 text-sm" disabled={working} onClick={() => void cancel()}>
        <ArrowLeft aria-hidden /> Cancel and use another email
      </Button>
    </AuthLayout>
  )
}

type Mode = "password" | "ask" | "link"

export function SignInPage() {
  const session = useApp((s) => s.session)
  const setSession = useApp((s) => s.setSession)
  const [mode, setMode] = useState<Mode>("password")
  const [email, setEmail] = useState("")
  const [password, setPassword] = useState("")
  const [sent, setSent] = useState(false)
  const [ended, setEnded] = useState(false)
  const [error, setError] = useState("")
  const [working, setWorking] = useState(false)
  const [params] = useSearchParams()
  const github = githubOutcome(params.get("github"))

  if (session?.signedIn) return <Navigate to={session.needsOnboarding ? "/onboarding" : "/"} replace />
  if (session?.pending) {
    return (
      <Waiting
        email={session.pending.email}
        code={session.pending.code}
        notice={github?.ok ? github.message : undefined}
        onEnded={() => {
          setEnded(true)
          setMode("ask")
        }}
      />
    )
  }

  const bootstrap = session?.bootstrap === true
  const asking = bootstrap || mode === "ask"
  const mail = session?.mail === true
  const tailscale = session?.tailscale

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setWorking(true)
    setError("")
    setEnded(false)
    try {
      if (asking) {
        const form: Record<string, string> = { email: email.trim() }
        if (password) form.password = password
        await api.post("/api/signup", form)
        setSession(await api.session())
      } else if (mode === "password") {
        await api.post("/api/signin/password", { email: email.trim(), password })
        setSession(await api.session())
      } else {
        await api.post("/api/signin", { email: email.trim() })
        setSent(true)
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : asking ? "The request could not be sent." : mode === "password" ? "Sign in failed." : "The link could not be sent.")
    } finally {
      setWorking(false)
    }
  }

  const signInWithTailscale = async () => {
    setWorking(true)
    setError("")
    try {
      await api.post("/api/signin/tailscale")
      setSession(await api.session())
    } catch (err) {
      setError(err instanceof Error ? err.message : "Tailscale sign-in did not go through.")
    } finally {
      setWorking(false)
    }
  }

  const switchMode = (next: Mode) => {
    setMode(next)
    setSent(false)
    setError("")
  }

  const title = bootstrap ? "Become the Operator" : asking ? "Ask for access" : mode === "link" ? "One-time link" : "Sign in"
  const showTailscale = Boolean(tailscale) && !bootstrap
  const showGithub = session?.github === true && !bootstrap
  const providers = showTailscale || showGithub
  const formPrimary = !providers
  const intro = bootstrap
    ? "This factory has no Operator yet. You will be the Operator, with every right on this factory."
    : asking
      ? `An Operator approves your request here in the app. You can choose a password now or sign in with a link later.${tailscale ? ` Your Tailscale login (${tailscale}) will be linked automatically once approved.` : ""}`
      : mode === "password"
        ? "Use your email and password."
        : mail
          ? "We send you a one-time link by email."
          : "Email is not set up on this factory: the link appears in the factory's terminal."
  const submitLabel = bootstrap ? "Become the Operator" : asking ? "Ask for access" : mode === "password" ? "Sign in" : sent ? "Send another link" : "Send me a link"

  return (
    <AuthLayout title={title} lights>
      <p className="text-muted-foreground mt-2 text-sm text-pretty">{intro}</p>
      {session?.environment === "staging" && (
        <p className="text-warning mt-4 flex items-start gap-2 text-xs text-pretty">
          <WarningCircle className="mt-px size-4 shrink-0" weight="fill" aria-hidden />
          <span>
            <strong>Staging sandbox.</strong> State branch <span className="font-mono">{session.stateBranch || "staging"}</span>, isolated from production.
          </span>
        </p>
      )}
      {error && <Problem message={error} />}
      {github && !github.ok && <Problem message={github.message} />}
      {ended && <Problem message="Your request is no longer waiting: an Operator did not let you in, or it expired. You can ask again." />}
      {providers && (
        <div className="mt-6 grid gap-2">
          {showTailscale && (
            <Button type="button" size="lg" className="h-10 w-full text-sm" disabled={working} onClick={() => void signInWithTailscale()}>
              <ShieldCheck aria-hidden />
              Continue with Tailscale ({tailscale})
            </Button>
          )}
          {showGithub && (
            <a href={githubSignInUrl} className={buttonVariants({ variant: showTailscale ? "outline" : "default", size: "lg", className: "h-10 w-full text-sm" })}>
              <GithubLogo weight="fill" aria-hidden />
              Continue with GitHub
            </a>
          )}
          <p className="text-muted-foreground mt-3 flex items-center gap-3 text-xs" aria-hidden>
            <span className="bg-border h-px flex-1" />
            or use your email
            <span className="bg-border h-px flex-1" />
          </p>
        </div>
      )}
      {mode === "link" && sent && !asking && (
        <div role="status" className="border-success mt-6 space-y-2 border-l-2 pl-4 text-sm">
          <p className="flex items-start gap-2 text-pretty">
            <EnvelopeSimple className="text-success mt-0.5 size-4 shrink-0" aria-hidden />
            If that address has an account, a sign-in link is on its way. It works once, for 15 minutes.
          </p>
          {!mail && <p className="text-muted-foreground text-pretty">Email is not set up on this factory: the link is in the factory's terminal. Ask the Operator for it.</p>}
        </div>
      )}
      <form onSubmit={(e) => void submit(e)} className={cn("grid gap-4", providers ? "mt-4" : "mt-6")}>
        <div className="grid gap-1.5">
          <Label htmlFor="email">Your email</Label>
          <Input id="email" type="email" value={email} onChange={(e) => setEmail(e.target.value)} required autoComplete="email" autoFocus={!providers} className="h-10 text-sm" />
        </div>
        {(asking || mode === "password") && (
          <div className="grid gap-1.5">
            <Label htmlFor="password">{asking ? "Password (optional, 8+ characters)" : "Password"}</Label>
            <Input
              id="password"
              type="password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              required={!asking}
              minLength={asking && password.length === 0 ? undefined : 8}
              autoComplete={asking ? "new-password" : "current-password"}
              className="h-10 text-sm"
            />
          </div>
        )}
        <Button
          type="submit"
          variant={formPrimary ? "default" : "outline"}
          size="lg"
          className="h-10 text-sm"
          disabled={working || !email.trim() || (mode === "password" && !asking && !password)}
        >
          {bootstrap ? <Crown aria-hidden /> : asking ? <UserPlus aria-hidden /> : mode === "password" ? <Key aria-hidden /> : <PaperPlaneTilt aria-hidden />}
          {submitLabel}
        </Button>
      </form>
      {!bootstrap && (
        <div className="mt-4 flex flex-col items-start">
          {mode !== "password" && (
            <Button type="button" variant="ghost" size="lg" className="text-muted-foreground -ml-4 h-9 text-sm" onClick={() => switchMode("password")}>
              Sign in with email and password
            </Button>
          )}
          {mode !== "ask" && (
            <Button type="button" variant="ghost" size="lg" className="text-muted-foreground -ml-4 h-9 text-sm" onClick={() => switchMode("ask")}>
              No account? Ask for access
            </Button>
          )}
          {mode !== "link" && (
            <Button type="button" variant="ghost" size="lg" className="text-muted-foreground -ml-4 h-9 text-sm" onClick={() => switchMode("link")}>
              {mail ? "Email me a one-time link instead" : "Use a one-time link from the terminal"}
            </Button>
          )}
        </div>
      )}
    </AuthLayout>
  )
}

export function LinkPage() {
  const [params] = useSearchParams()
  const token = params.get("t") ?? ""
  const bootstrap = params.get("b") === "1"
  const navigate = useNavigate()
  const setSession = useApp((s) => s.setSession)
  const [email, setEmail] = useState("")
  const [password, setPassword] = useState("")
  const [error, setError] = useState("")
  const [working, setWorking] = useState(false)
  const title = bootstrap ? "Become the Operator" : "Sign in"

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setWorking(true)
    setError("")
    try {
      const form: Record<string, string> = bootstrap ? { t: token, email: email.trim() } : { t: token }
      if (password) form.password = password
      await api.post("/api/link", form)
      const nextSession = await api.session()
      setSession(nextSession)
      navigate(nextSession.signedIn && nextSession.needsOnboarding ? "/onboarding" : "/", { replace: true })
    } catch (err) {
      setError(err instanceof Error ? err.message : "This link did not work.")
      setWorking(false)
    }
  }

  return (
    <AuthLayout title={title}>
      <p className="text-muted-foreground mt-2 text-sm text-pretty">
        {bootstrap
          ? "This link comes from the factory's terminal. Whoever uses it becomes an Operator, with every right on this factory."
          : "This link works once. Confirm to sign in on this device."}
      </p>
      {error && <Problem message={error} />}
      <form onSubmit={(e) => void submit(e)} className="mt-6 grid gap-4">
        {bootstrap && (
          <div className="grid gap-1.5">
            <Label htmlFor="email">Your email</Label>
            <Input id="email" type="email" value={email} onChange={(e) => setEmail(e.target.value)} required autoComplete="email" autoFocus className="h-10 text-sm" />
          </div>
        )}
        <div className="grid gap-1.5">
          <Label htmlFor="link-password">Set a password (optional, 8+ characters)</Label>
          <Input
            id="link-password"
            type="password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            minLength={password.length === 0 ? undefined : 8}
            autoComplete="new-password"
            className="h-10 text-sm"
          />
        </div>
        <Button type="submit" size="lg" className="h-10 text-sm" disabled={working || !token}>
          {title}
        </Button>
      </form>
    </AuthLayout>
  )
}
