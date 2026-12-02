import { ExampleScene } from "@/client/components/three/ExampleScene"
import { SceneStage } from "@/client/components/three/SceneStage"
import { Badge } from "@/client/components/optics/badge"
import { Card, CardContent } from "@/client/components/optics/card"
import { site } from "@/shared/site"

export function HomePage() {
  return (
    <>
      <h1 className="max-w-3xl">{site.description}</h1>
      <p className="text-muted-foreground mt-4 flex items-center gap-2 text-sm">
        <Badge variant="outline">WebGL</Badge>
        Drag to turn it, scroll or pinch to zoom.
      </p>
      <Card className="mt-8 p-2">
        <CardContent className="p-0">
          <SceneStage label="A 3D knot you can turn by dragging">
            <ExampleScene />
          </SceneStage>
        </CardContent>
      </Card>
    </>
  )
}
