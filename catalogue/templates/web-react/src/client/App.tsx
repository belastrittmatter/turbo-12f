import type { ComponentType } from "react"
import { Route, Routes } from "react-router"

import { SiteLayout } from "@/client/components/layout/SiteLayout"
import { Toaster } from "@/client/components/optics/sonner"
import { HomePage } from "@/client/pages/HomePage"
import { NotFoundPage } from "@/client/pages/NotFoundPage"
import { pageRoutes, type PagePath } from "@/shared/routes"

const pages: Record<PagePath, ComponentType> = {
  "/": HomePage,
}

export function App() {
  return (
    <>
      <Routes>
        <Route element={<SiteLayout />}>
          {pageRoutes.map((path) => {
            const Page = pages[path]
            return <Route key={path} path={path} element={<Page />} />
          })}
          <Route path="*" element={<NotFoundPage />} />
        </Route>
      </Routes>
      <Toaster position="bottom-right" />
    </>
  )
}
