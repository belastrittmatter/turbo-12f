import { useState, useSyncExternalStore } from "react"

export type MotionInputs = {
  // The person asked their device for less motion.
  reducedMotion: boolean
  // The tab is in the background: nobody sees a frame, so none is drawn.
  hidden: boolean
  // A browser driven by a test or a screen-shot tool: it gets one fixed frame, so shots of the scene are identical.
  automated: boolean
  // What the person chose with the Play / Pause button; null until they press it.
  choice: "play" | "pause" | null
}

// One rule for whether the scene draws frames continuously. Reduced motion and automation start it paused, and the
// person can still press Play. A hidden tab always stops it.
export function shouldAnimate({ reducedMotion, hidden, automated, choice }: MotionInputs): boolean {
  if (hidden) return false
  if (choice !== null) return choice === "play"
  return !reducedMotion && !automated
}

const reducedQuery = "(prefers-reduced-motion: reduce)"

function subscribeReduced(onChange: () => void): () => void {
  const list = window.matchMedia(reducedQuery)
  list.addEventListener("change", onChange)
  return () => list.removeEventListener("change", onChange)
}

function subscribeVisibility(onChange: () => void): () => void {
  document.addEventListener("visibilitychange", onChange)
  return () => document.removeEventListener("visibilitychange", onChange)
}

const reducedNow = () => window.matchMedia(reducedQuery).matches
const hiddenNow = () => document.visibilityState === "hidden"
const automatedNow = () => navigator.webdriver === true && !new URLSearchParams(window.location.search).has("animate")

export function useSceneMotion() {
  const reducedMotion = useSyncExternalStore(subscribeReduced, reducedNow, () => false)
  const hidden = useSyncExternalStore(subscribeVisibility, hiddenNow, () => false)
  const automated = automatedNow()
  const [choice, setChoice] = useState<MotionInputs["choice"]>(null)
  const animating = shouldAnimate({ reducedMotion, hidden, automated, choice })
  const toggle = () => setChoice(animating ? "pause" : "play")
  return { animating, reducedMotion, toggle }
}
