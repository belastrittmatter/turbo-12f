import { useRef } from "react"
import { OrbitControls } from "@react-three/drei"
import { useFrame, useThree } from "@react-three/fiber"
import type { Mesh } from "three"

// The starter scene: a knot you can drag to turn. Replace it with your own; keep the pattern:
// - move things inside useFrame only while `running`, scaled by delta, so a paused scene stays exactly where it is;
// - no HDR or texture fetched from another site: every asset ships with the project (put files in public/).
export function ExampleScene() {
  const knot = useRef<Mesh>(null)
  const running = useThree((state) => state.frameloop === "always")

  useFrame((_, delta) => {
    if (running && knot.current) knot.current.rotation.y += Math.min(delta, 0.1) * 0.6
  })

  return (
    <>
      <ambientLight intensity={0.6} />
      <directionalLight position={[3, 4, 5]} intensity={2.2} />
      <mesh ref={knot} rotation={[0.5, 0.6, 0]}>
        <torusKnotGeometry args={[1, 0.34, 160, 24]} />
        <meshStandardMaterial color="#6366f1" metalness={0.25} roughness={0.35} />
      </mesh>
      <OrbitControls makeDefault enablePan={false} enableDamping minDistance={3} maxDistance={9} />
    </>
  )
}
