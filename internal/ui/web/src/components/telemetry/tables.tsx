import type { ReactNode } from "react"

import { ScrollRegion } from "@/components/scroll-region"
import { cn } from "@/lib/utils"

export type Column<T> = { head: string; align?: "left" | "right"; cell: (row: T) => ReactNode; wrap?: boolean }

/** A plain table for Detailed view: hairline rows, numbers right-aligned and tabular, no card around it. */
export function DataTable<T>({ label, columns, rows, rowKey }: { label: string; columns: Column<T>[]; rows: T[]; rowKey: (row: T, index: number) => string }) {
  return (
    <ScrollRegion label={label}>
      <table className="w-full text-sm tabular-nums">
        <thead>
          <tr className="text-muted-foreground border-b text-left text-xs">
            {columns.map((c, i) => (
              <th key={c.head} scope="col" className={cn("py-2 font-medium", i === 0 ? "pr-3" : "px-3", c.align === "right" && "text-right")}>
                {c.head}
              </th>
            ))}
          </tr>
        </thead>
        <tbody className="divide-y">
          {rows.map((row, r) => (
            <tr key={rowKey(row, r)}>
              {columns.map((c, i) => {
                const cls = cn("py-2.5", i === 0 ? "pr-3 text-left" : "px-3", c.align === "right" && "text-right", c.wrap ? "min-w-48 align-top" : "whitespace-nowrap")
                return i === 0 ? (
                  <th key={c.head} scope="row" className={cn(cls, "font-medium")}>
                    {c.cell(row)}
                  </th>
                ) : (
                  <td key={c.head} className={cls}>
                    {c.cell(row)}
                  </td>
                )
              })}
            </tr>
          ))}
        </tbody>
      </table>
    </ScrollRegion>
  )
}
