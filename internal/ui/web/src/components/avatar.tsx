import { useEffect } from "react"

import { AVATAR_PRESETS, initialsOf, parsePicture, presetLabels, type AvatarPreset } from "@/lib/avatar"
import { loadPeople, usePerson } from "@/lib/people"
import { cn } from "@/lib/utils"

const bars = ["var(--primary)", "var(--info)", "var(--success)", "var(--warning)", "var(--danger)"]

/** The generated pictures, drawn from tokens in a 24x24 box. Racing cues, nothing that reads as a face or a letter. */
function PresetArt({ name }: { name: AvatarPreset }) {
  const i = AVATAR_PRESETS.indexOf(name)
  const a = bars[i % bars.length]
  const b = bars[(i + 2) % bars.length]
  const ink = "var(--background)"
  switch (name) {
    case "orchid-kerb":
      return (
        <>
          <rect width="24" height="24" fill={a} />
          {[0, 1, 2, 3].map((n) => (
            <path key={n} d={`M${-6 + n * 8} 24 L${6 + n * 8} 0 L${10 + n * 8} 0 L${-2 + n * 8} 24Z`} fill={ink} opacity=".8" />
          ))}
        </>
      )
    case "chequer":
      return (
        <>
          <rect width="24" height="24" fill={ink} />
          {Array.from({ length: 16 }, (_, n) => ((n % 4) + Math.floor(n / 4)) % 2 === 0 && <rect key={n} x={(n % 4) * 6} y={Math.floor(n / 4) * 6} width="6" height="6" fill={a} />)}
        </>
      )
    case "pit-lane":
      return (
        <>
          <rect width="24" height="24" fill={a} />
          {[5, 10, 15, 20].map((y) => (
            <rect key={y} x="0" y={y - 1} width="24" height="2" fill={ink} opacity=".75" />
          ))}
        </>
      )
    case "apex":
      return (
        <>
          <rect width="24" height="24" fill={ink} />
          <path d="M-2 22 C 6 22 8 14 12 12 C 16 10 18 2 26 2" stroke={a} strokeWidth="3" fill="none" />
          <circle cx="12" cy="12" r="2.2" fill={b} />
        </>
      )
    case "slipstream":
      return (
        <>
          <rect width="24" height="24" fill={ink} />
          {[6, 12, 18].map((y, n) => (
            <path key={y} d={`M-2 ${y + 3} C 8 ${y - 5} 16 ${y + 5} 26 ${y - 3}`} stroke={n === 1 ? a : b} strokeWidth="2.2" fill="none" />
          ))}
        </>
      )
    case "paddock":
      return (
        <>
          <rect width="24" height="24" fill={a} />
          {Array.from({ length: 9 }, (_, n) => (
            <circle key={n} cx={4 + (n % 3) * 8} cy={4 + Math.floor(n / 3) * 8} r="1.8" fill={ink} opacity=".85" />
          ))}
        </>
      )
    case "lights-out":
      return (
        <>
          <rect width="24" height="24" fill={ink} />
          {[3, 7.5, 12, 16.5, 21].map((x, n) => (
            <circle key={x} cx={x} cy="12" r="1.7" fill={n < 3 ? a : b} />
          ))}
        </>
      )
    case "podium":
      return (
        <>
          <rect width="24" height="24" fill={ink} />
          <rect x="2" y="12" width="6" height="12" fill={b} />
          <rect x="9" y="6" width="6" height="18" fill={a} />
          <rect x="16" y="14" width="6" height="10" fill={b} />
        </>
      )
    case "grid":
      return (
        <>
          <rect width="24" height="24" fill={ink} />
          <rect x="3" y="3" width="8" height="8" fill={a} />
          <rect x="13" y="7" width="8" height="8" fill={b} />
          <rect x="3" y="14" width="8" height="8" fill={b} />
        </>
      )
    case "sector":
      return (
        <>
          <rect width="24" height="24" fill={ink} />
          <path d="M12 12 L12 2 A10 10 0 0 1 20.7 17Z" fill={a} />
          <path d="M12 12 L20.7 17 A10 10 0 0 1 3.3 17Z" fill={b} />
        </>
      )
    case "lap":
      return (
        <>
          <rect width="24" height="24" fill={ink} />
          <circle cx="12" cy="12" r="8" stroke={a} strokeWidth="3" fill="none" />
          <circle cx="12" cy="12" r="3" fill={b} />
        </>
      )
    case "turbo":
      return (
        <>
          <rect width="24" height="24" fill={a} />
          <path d="M12 3 L20 12 L12 21 L4 12Z" fill={ink} opacity=".85" />
          <path d="M12 8 L16 12 L12 16 L8 12Z" fill={b} />
        </>
      )
  }
}

/**
 * A person's avatar or a team's icon from its descriptor. Without one it draws the initials of `label`. It is
 * decorative: the name is always written beside it.
 */
export function Avatar({ descriptor, label, square = false, letters = 2, className }: { descriptor?: string; label: string; square?: boolean; letters?: 1 | 2; className?: string }) {
  const picture = parsePicture(descriptor)
  return (
    <span
      aria-hidden
      className={cn(
        "bg-secondary text-secondary-foreground relative grid size-8 shrink-0 place-items-center overflow-hidden border text-xs font-semibold",
        square ? "rounded-md" : "rounded-full",
        className,
      )}
    >
      {picture.kind === "image" ? (
        <img src={picture.url} alt="" loading="lazy" className="size-full object-cover" />
      ) : picture.kind === "preset" ? (
        <svg viewBox="0 0 24 24" className="size-full" role="img" aria-label={presetLabels[picture.name]}>
          <PresetArt name={picture.name} />
        </svg>
      ) : (
        initialsOf(label).slice(0, letters)
      )}
    </span>
  )
}

/** A person by email: their picture when the viewer shares a team with them, else their initials. */
export function PersonAvatar({ email, label, descriptor, className }: { email: string; label?: string; descriptor?: string; className?: string }) {
  const person = usePerson(email)
  useEffect(() => {
    if (descriptor === undefined) void loadPeople()
  }, [descriptor])
  return <Avatar descriptor={descriptor ?? person?.avatar} label={label || email} className={className} />
}

/** A team's icon; initials of its name when it has none. */
export function TeamIcon({ icon, name, className }: { icon?: string; name: string; className?: string }) {
  return <Avatar square letters={1} descriptor={icon} label={name} className={className} />
}
