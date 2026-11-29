import { Check, MagnifyingGlass } from "@phosphor-icons/react"
import { useEffect, useMemo, useRef, useState } from "react"

import type { KnownContact } from "@/api/types"
import { Badge } from "@/components/optics/badge"
import { Input } from "@/components/optics/input"
import { cn } from "@/lib/utils"

function normalize(v: string) {
  return v.trim().toLowerCase()
}

function useDismissOnOutside(open: boolean, wrapRef: React.RefObject<HTMLDivElement | null>, onClose: () => void) {
  useEffect(() => {
    if (!open) return
    const onPointerDown = (e: PointerEvent) => {
      if (wrapRef.current && !wrapRef.current.contains(e.target as Node | null)) {
        onClose()
      }
    }
    document.addEventListener("pointerdown", onPointerDown)
    return () => document.removeEventListener("pointerdown", onPointerDown)
  }, [open, onClose, wrapRef])
}

export function EmailCombobox({
  id,
  value,
  onChange,
  contacts,
  onSelectContact,
  placeholder = "teammate@example.com",
  disabled,
  required,
  className,
  allowHandle = false,
}: {
  id: string
  value: string
  onChange: (value: string) => void
  contacts: KnownContact[]
  onSelectContact?: (contact: KnownContact) => void
  placeholder?: string
  disabled?: boolean
  required?: boolean
  className?: string
  allowHandle?: boolean
}) {
  const [open, setOpen] = useState(false)
  const wrapRef = useRef<HTMLDivElement>(null)
  useDismissOnOutside(open, wrapRef, () => setOpen(false))

  const filtered = useMemo(() => {
    const q = normalize(value)
    const list = contacts.filter((c) => c.email.trim() !== "")
    if (!q) return list
    return list.filter(
      (c) =>
        normalize(c.email).includes(q) ||
        (c.tailscale ? normalize(c.tailscale).includes(q) : false) ||
        (allowHandle && c.handle ? normalize(c.handle).includes(q.replace(/^@/, "")) : false),
    )
  }, [allowHandle, contacts, value])

  const hasSuggestions = contacts.length > 0
  const showDropdown = open && hasSuggestions && !disabled

  return (
    <div ref={wrapRef} className={cn("relative", className)}>
      <Input
        id={id}
        type={allowHandle ? "text" : "email"}
        value={value}
        onFocus={() => {
          if (hasSuggestions && !disabled) setOpen(true)
        }}
        onClick={() => {
          if (hasSuggestions && !disabled) setOpen(true)
        }}
        onChange={(e) => {
          onChange(e.target.value)
          if (hasSuggestions && !open) setOpen(true)
        }}
        onBlur={(e) => {
          if (!wrapRef.current?.contains(e.relatedTarget as Node | null)) {
            setOpen(false)
          }
        }}
        onKeyDown={(e) => {
          if (e.key === "Escape" || e.key === "Tab") setOpen(false)
        }}
        placeholder={placeholder}
        disabled={disabled}
        required={required}
        autoComplete="off"
        aria-autocomplete={hasSuggestions ? "list" : undefined}
        aria-expanded={hasSuggestions ? showDropdown : undefined}
        className="h-9 text-sm"
      />
      {showDropdown && (
        <div className="bg-popover text-popover-foreground ring-foreground/10 absolute top-full right-0 left-0 z-50 mt-1.5 min-w-64 rounded-lg p-1.5 shadow-md ring-1">
          <div className="text-muted-foreground flex items-center justify-between px-2 py-1 text-[0.6875rem] font-medium">
            <span className="flex items-center gap-1">
              <MagnifyingGlass className="size-3" aria-hidden />
              {filtered.length > 0 ? "People you worked with" : "Type a new email address"}
            </span>
            {value.trim() && (
              <button
                type="button"
                className="hover:text-foreground text-[0.6875rem] underline underline-offset-2"
                onMouseDown={(e) => e.preventDefault()}
                onClick={() => {
                  onChange("")
                }}
              >
                Clear
              </button>
            )}
          </div>
          {filtered.length > 0 ? (
            <ul role="listbox" aria-label="Known people" className="max-h-56 overflow-y-auto py-0.5">
              {filtered.map((c) => {
                const selected = normalize(c.email) === normalize(value)
                return (
                  <li key={c.email}>
                    <button
                      type="button"
                      role="option"
                      aria-selected={selected}
                      onMouseDown={(e) => e.preventDefault()}
                      onClick={() => {
                        onChange(c.email)
                        onSelectContact?.(c)
                        setOpen(false)
                      }}
                      className={cn(
                        "hover:bg-accent hover:text-accent-foreground flex w-full items-center justify-between gap-2 rounded-md px-2 py-1.5 text-left text-xs transition-colors",
                        selected && "bg-accent/70",
                      )}
                    >
                      <div className="min-w-0 flex-1">
                        <div className="truncate font-medium">{c.email}</div>
                        {allowHandle && c.handle && <div className="text-muted-foreground truncate font-mono text-[0.6875rem]">@{c.handle}</div>}
                        {c.tailscale && <div className="text-muted-foreground truncate font-mono text-[0.6875rem]">{c.tailscale}</div>}
                      </div>
                      <div className="flex shrink-0 items-center gap-1">
                        {c.operator && <Badge variant="outline" className="h-4 px-1 text-[0.625rem]">Operator</Badge>}
                        {c.source === "pending" && <Badge variant="secondary" className="h-4 px-1 text-[0.625rem]">Pending</Badge>}
                        {selected && <Check className="text-primary size-3.5" aria-hidden />}
                      </div>
                    </button>
                  </li>
                )
              })}
            </ul>
          ) : (
            <p className="text-muted-foreground px-2 py-2 text-xs">
              Press Tab or keep typing to invite <span className="text-foreground font-medium">{value.trim()}</span>.
            </p>
          )}
        </div>
      )}
    </div>
  )
}

export function TailscaleCombobox({
  id,
  value,
  onChange,
  contacts,
  placeholder = "name@github",
  disabled,
  className,
}: {
  id: string
  value: string
  onChange: (value: string) => void
  contacts: KnownContact[]
  placeholder?: string
  disabled?: boolean
  className?: string
}) {
  const [open, setOpen] = useState(false)
  const wrapRef = useRef<HTMLDivElement>(null)
  useDismissOnOutside(open, wrapRef, () => setOpen(false))

  const handleOptions = useMemo(() => {
    const seen = new Set<string>()
    const items: { tailscale: string; email?: string }[] = []
    for (const c of contacts) {
      const ts = c.tailscale?.trim()
      if (!ts) continue
      const key = ts.toLowerCase()
      if (seen.has(key)) continue
      seen.add(key)
      items.push({ tailscale: ts, email: c.email })
    }
    const q = normalize(value)
    if (!q) return items
    return items.filter((it) => normalize(it.tailscale).includes(q) || (it.email ? normalize(it.email).includes(q) : false))
  }, [contacts, value])

  const hasAny = contacts.some((c) => Boolean(c.tailscale?.trim()))
  const showDropdown = open && hasAny && !disabled

  return (
    <div ref={wrapRef} className={cn("relative", className)}>
      <Input
        id={id}
        value={value}
        onFocus={() => {
          if (hasAny && !disabled) setOpen(true)
        }}
        onClick={() => {
          if (hasAny && !disabled) setOpen(true)
        }}
        onChange={(e) => {
          onChange(e.target.value)
          if (hasAny && !open) setOpen(true)
        }}
        onBlur={(e) => {
          if (!wrapRef.current?.contains(e.relatedTarget as Node | null)) {
            setOpen(false)
          }
        }}
        onKeyDown={(e) => {
          if (e.key === "Escape" || e.key === "Tab") setOpen(false)
        }}
        placeholder={placeholder}
        disabled={disabled}
        autoComplete="off"
        aria-autocomplete={hasAny ? "list" : undefined}
        aria-expanded={hasAny ? showDropdown : undefined}
        className="h-9 font-mono text-sm"
      />
      {showDropdown && (
        <div className="bg-popover text-popover-foreground ring-foreground/10 absolute top-full right-0 left-0 z-50 mt-1.5 min-w-60 rounded-lg p-1.5 shadow-md ring-1">
          <div className="text-muted-foreground flex items-center justify-between px-2 py-1 text-[0.6875rem] font-medium">
            <span>Known Tailscale logins</span>
            {value.trim() && (
              <button
                type="button"
                className="hover:text-foreground text-[0.6875rem] underline underline-offset-2"
                onMouseDown={(e) => e.preventDefault()}
                onClick={() => onChange("")}
              >
                Clear
              </button>
            )}
          </div>
          {handleOptions.length > 0 ? (
            <ul role="listbox" aria-label="Known Tailscale logins" className="max-h-52 overflow-y-auto py-0.5">
              {handleOptions.map((item) => {
                const selected = normalize(item.tailscale) === normalize(value)
                return (
                  <li key={item.tailscale}>
                    <button
                      type="button"
                      role="option"
                      aria-selected={selected}
                      onMouseDown={(e) => e.preventDefault()}
                      onClick={() => {
                        onChange(item.tailscale)
                        setOpen(false)
                      }}
                      className={cn(
                        "hover:bg-accent hover:text-accent-foreground flex w-full items-center justify-between gap-2 rounded-md px-2 py-1.5 text-left text-xs transition-colors",
                        selected && "bg-accent/70",
                      )}
                    >
                      <div className="min-w-0 flex-1">
                        <div className="truncate font-mono font-medium">{item.tailscale}</div>
                        {item.email && <div className="text-muted-foreground truncate text-[0.6875rem]">{item.email}</div>}
                      </div>
                      {selected && <Check className="text-primary size-3.5 shrink-0" aria-hidden />}
                    </button>
                  </li>
                )
              })}
            </ul>
          ) : (
            <p className="text-muted-foreground px-2 py-2 text-xs">No saved login matches “{value.trim()}”.</p>
          )}
        </div>
      )}
    </div>
  )
}
