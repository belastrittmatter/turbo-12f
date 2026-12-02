import { describe, expect, it } from "vitest"

import { shouldAnimate, type MotionInputs } from "@/client/lib/motion"

const base: MotionInputs = { reducedMotion: false, hidden: false, automated: false, choice: null }

describe("shouldAnimate", () => {
  it("animates by default", () => {
    expect(shouldAnimate(base)).toBe(true)
  })

  it("starts paused for a person who asked for reduced motion", () => {
    expect(shouldAnimate({ ...base, reducedMotion: true })).toBe(false)
  })

  it("starts paused in an automated browser, so screen shots of the scene are identical", () => {
    expect(shouldAnimate({ ...base, automated: true })).toBe(false)
  })

  it("lets the person press Play despite reduced motion or automation, and Pause otherwise", () => {
    expect(shouldAnimate({ ...base, reducedMotion: true, choice: "play" })).toBe(true)
    expect(shouldAnimate({ ...base, automated: true, choice: "play" })).toBe(true)
    expect(shouldAnimate({ ...base, choice: "pause" })).toBe(false)
  })

  it("never animates in a background tab, whatever was chosen", () => {
    expect(shouldAnimate({ ...base, hidden: true })).toBe(false)
    expect(shouldAnimate({ ...base, hidden: true, choice: "play" })).toBe(false)
  })
})
