import { ArrowLeft, Crown, EnvelopeSimple, GithubLogo, Key, PaperPlaneTilt, ShieldCheck, UserPlus, WarningCircle } from "@phosphor-icons/react"
import { useState, type FormEvent } from "react"
import { Navigate, useNavigate, useSearchParams } from "react-router"

import { api } from "@/api/client"
import { AuthLayout } from "@/components/auth-layout"
import { Alert, AlertDescription } from "@/components/optics/alert"
import { Button, buttonVariants } from "@/components/optics/button"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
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

type Mode = "password" | "signup" | "link"

/** After a sign-up that has to prove the address: the page says where to look and lets the person start over. */
function CheckMail({ email, onBack }: { email: string; onBack: () => void }) {
  return (
    <AuthLayout title="Check your email">
      <div role="status" className="border-success mt-6 space-y-2 border-l-2 pl-4 text-sm">
        <p className="flex items-start gap-2 text-pretty">
          <EnvelopeSimple className="text-success mt-0.5 size-4 shrink-0" aria-hidden />
          <span>
            If <span className="font-medium break-all">{email}</span> can get mail, a link is on its way. Open it to finish: it works once, for 15 minutes.
          </span>
        </p>
        <p className="text-muted-foreground text-pretty">When you open it you land in your own workspace, ready to start.</p>
      </div>
      <Button type="button" variant="ghost" size="lg" className="mt-6 -ml-4 h-9 text-sm" onClick={onBack}>
        <ArrowLeft aria-hidden /> Use another email
      </Button>
    </AuthLayout>
  )
}

export function SignInPage() {
  const session = useApp((s) => s.session)
  const setSession = useApp((s) => s.setSession)
  const [mode, setMode] = useState<Mode>("password")
  const [email, setEmail] = useState("")
  const [password, setPassword] = useState("")
  const [sent, setSent] = useState(false)
  const [verify, setVerify] = useState(false)
  const [error, setError] = useState("")
  const [working, setWorking] = useState(false)
  const [params] = useSearchParams()
  const github = githubOutcome(params.get("github"))

  if (session?.signedIn) return <Navigate to={session.needsOnboarding ? "/onboarding" : "/"} replace />
  if (verify) {
    return (
      <CheckMail
        email={email.trim()}
        onBack={() => {
          setVerify(false)
          setPassword("")
        }}
      />
    )
  }

  const bootstrap = session?.bootstrap === true
  const signingUp = bootstrap || mode === "signup"
  const mail = session?.mail === true
  const tailscale = session?.tailscale
  const canSignUpByEmail = session?.signUp === true

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setWorking(true)
    setError("")
    try {
      if (signingUp) {
        const form: Record<string, string> = { email: email.trim() }
        if (password) form.password = password
        const res = await api.post<{ signedIn?: boolean; verify?: boolean }>("/api/signup", form)
        if (res.verify) setVerify(true)
        else setSession(await api.session())
      } else if (mode === "password") {
        await api.post("/api/signin/password", { email: email.trim(), password })
        setSession(await api.session())
      } else {
        await api.post("/api/signin", { email: email.trim() })
        setSent(true)
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : signingUp ? "The account could not be created." : mode === "password" ? "Sign in failed." : "The link could not be sent.")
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

  const title = bootstrap ? "Become the Operator" : signingUp ? "Create your account" : mode === "link" ? "One-time link" : "Sign in"
  const showTailscale = Boolean(tailscale) && !bootstrap && !signingUp
  const showGithub = session?.github === true && !bootstrap
  const providers = showTailscale || showGithub
  const showForm = !signingUp || canSignUpByEmail
  const formPrimary = !providers
  const passwordRequired = signingUp && !mail
  const intro = bootstrap
    ? "This factory has no Operator yet. You will be the Operator, with every right on this factory."
    : signingUp
      ? mail
        ? "Anyone can sign up. We email you a link to confirm your address, and you get your own workspace. To join a team, open it and ask its admins."
        : "Anyone can sign up and gets their own workspace. To join a team, open it and ask its admins."
      : mode === "password"
        ? "Use your email and password."
        : mail
          ? "We send you a one-time link by email."
          : "Email is not set up on this factory: the link appears in the factory's terminal."
  const submitLabel = bootstrap ? "Become the Operator" : signingUp ? "Create account" : mode === "password" ? "Sign in" : sent ? "Send another link" : "Send me a link"

  return (
    <AuthLayout title={title} lights>
      <p className="text-muted-foreground mt-2 text-sm text-pretty">{intro}</p>
      {signingUp && tailscale && showForm && <p className="text-muted-foreground mt-2 text-sm text-pretty">Your Tailscale login ({tailscale}) is linked to the new account.</p>}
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
          {showForm && (
            <p className="text-muted-foreground mt-3 flex items-center gap-3 text-xs" aria-hidden>
              <span className="bg-border h-px flex-1" />
              or use your email
              <span className="bg-border h-px flex-1" />
            </p>
          )}
        </div>
      )}
      {mode === "link" && sent && !signingUp && (
        <div role="status" className="border-success mt-6 space-y-2 border-l-2 pl-4 text-sm">
          <p className="flex items-start gap-2 text-pretty">
            <EnvelopeSimple className="text-success mt-0.5 size-4 shrink-0" aria-hidden />
            If that address has an account, a sign-in link is on its way. It works once, for 15 minutes.
          </p>
          {!mail && <p className="text-muted-foreground text-pretty">Email is not set up on this factory: the link is in the factory's terminal. Ask the Operator for it.</p>}
        </div>
      )}
      {!showForm && (
        <p role="status" className="text-muted-foreground mt-6 text-sm text-pretty">
          {showGithub
            ? "Signing up with an email address needs this factory to send mail. Continue with GitHub, or ask a team admin for an invite link."
            : "Signing up with an email address needs this factory to send mail. Ask a team admin or the Operator for an invite link."}
        </p>
      )}
      {showForm && (
        <form onSubmit={(e) => void submit(e)} className={cn("grid gap-4", providers ? "mt-4" : "mt-6")}>
          <div className="grid gap-1.5">
            <Label htmlFor="email">Your email</Label>
            <Input id="email" type="email" value={email} onChange={(e) => setEmail(e.target.value)} required autoComplete="email" autoFocus={!providers} className="h-10 text-sm" />
          </div>
          {(signingUp || mode === "password") && (
            <div className="grid gap-1.5">
              <Label htmlFor="password">{signingUp ? (passwordRequired ? "Password (8+ characters)" : "Password (optional, 8+ characters)") : "Password"}</Label>
              <Input
                id="password"
                type="password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                required={!signingUp || passwordRequired}
                minLength={signingUp && password.length === 0 && !passwordRequired ? undefined : 8}
                autoComplete={signingUp ? "new-password" : "current-password"}
                className="h-10 text-sm"
              />
            </div>
          )}
          <Button
            type="submit"
            variant={formPrimary ? "default" : "outline"}
            size="lg"
            className="h-10 text-sm"
            disabled={working || !email.trim() || (mode === "password" && !signingUp && !password) || (passwordRequired && !password)}
          >
            {bootstrap ? <Crown aria-hidden /> : signingUp ? <UserPlus aria-hidden /> : mode === "password" ? <Key aria-hidden /> : <PaperPlaneTilt aria-hidden />}
            {submitLabel}
          </Button>
        </form>
      )}
      {!bootstrap && (
        <div className="mt-4 flex flex-col items-start">
          {mode !== "password" && (
            <Button type="button" variant="ghost" size="lg" className="text-muted-foreground -ml-4 h-9 text-sm" onClick={() => switchMode("password")}>
              {mode === "signup" ? "Already have an account? Sign in" : "Sign in with email and password"}
            </Button>
          )}
          {mode !== "signup" && (
            <Button type="button" variant="ghost" size="lg" className="text-muted-foreground -ml-4 h-9 text-sm" onClick={() => switchMode("signup")}>
              No account? Create one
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
