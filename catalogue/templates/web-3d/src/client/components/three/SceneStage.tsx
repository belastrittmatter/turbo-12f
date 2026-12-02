import { useRef, useState, type ReactNode } from "react"
import { Canvas, useFrame } from "@react-three/fiber"
import { Box, Pause, Play } from "lucide-react"

import { Button } from "@/client/components/optics/button"
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/client/components/optics/empty"
import { Spinner } from "@/client/components/optics/spinner"
import { useSceneMotion } from "@/client/lib/motion"
import { webglAvailable } from "@/client/lib/webgl"

// Tells the page the scene has drawn its first frame, so tests and screen shots wait for it instead of a timer.
function FirstFrame({ onDrawn }: { onDrawn: () => void }) {
  const done = useRef(false)
  useFrame(() => {
    if (done.current) return
    done.current = true
    requestAnimationFrame(onDrawn)
  })
  return null
}

// The wrapper every 3D scene of the project goes through. Defaults that keep a phone cool:
// - dpr is clamped to 1-2, so a 3x display does not draw 9 pixels for each one it shows;
// - frames are drawn only while the scene animates (frameloop "always"); paused it draws on demand, when the camera
//   moves or something changes;
// - it pauses by itself in a background tab and under reduced motion (see lib/motion.ts).
// `data-paused` and `data-ready` on the wrapper are the hooks for tests: wait for `data-ready="true"`, and the paused
// scene is one fixed frame.
export function SceneStage({ label, children }: { label: string; children: ReactNode }) {
  const { animating, toggle } = useSceneMotion()
  const [webgl] = useState(webglAvailable)
  const [drawn, setDrawn] = useState(false)
  return (
    <div
      data-scene=""
      data-paused={!animating}
      data-ready={webgl ? drawn : false}
      className="bg-muted/40 relative aspect-[4/3] w-full overflow-hidden rounded-xl border sm:aspect-[16/9]"
    >
      {webgl ? (
        <Canvas
          role="img"
          aria-label={label}
          frameloop={animating ? "always" : "demand"}
          dpr={[1, 2]}
          camera={{ position: [0, 0, 5], fov: 45 }}
          gl={{ antialias: true, powerPreference: "high-performance" }}
        >
          <FirstFrame onDrawn={() => setDrawn(true)} />
          {children}
        </Canvas>
      ) : (
        <Empty className="h-full">
          <EmptyHeader>
            <EmptyMedia variant="icon">
              <Box />
            </EmptyMedia>
            <EmptyTitle className="text-base">3D is unavailable</EmptyTitle>
            <EmptyDescription className="text-sm">This browser or device cannot draw WebGL, so the scene cannot show here.</EmptyDescription>
          </EmptyHeader>
        </Empty>
      )}
      {webgl && !drawn && (
        <div className="absolute inset-0 grid place-items-center" aria-hidden="true">
          <Spinner />
        </div>
      )}
      {webgl && (
        <Button variant="secondary" size="sm" className="absolute right-3 bottom-3" onClick={toggle}>
          {animating ? <Pause /> : <Play />}
          {animating ? "Pause" : "Play"}
        </Button>
      )}
    </div>
  )
}
