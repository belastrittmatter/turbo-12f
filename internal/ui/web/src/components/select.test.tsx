import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react"
import { afterEach, expect, test } from "vite-plus/test"

import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/optics/select"

afterEach(() => {
  cleanup()
})

test("SelectValue and bare SelectItem labels carry single-line ellipsis truncation classes", async () => {
  const longLabel = "very-long-unwrapped-option-label-that-must-truncate-before-indicator"
  render(
    <Select defaultValue="long" items={[{ value: "long", label: longLabel }]}>
      <SelectTrigger aria-label="Item" className="w-48">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        <SelectItem value="long">{longLabel}</SelectItem>
      </SelectContent>
    </Select>,
  )

  const trigger = screen.getByRole("combobox", { name: "Item" })
  const valueEl = trigger.querySelector('[data-slot="select-value"]')
  expect(valueEl?.className).toContain("block")
  expect(valueEl?.className).toContain("min-w-0")
  expect(valueEl?.className).toContain("truncate")
  expect(trigger.className).not.toContain("*:data-[slot=select-value]:flex")
  expect(trigger.className).not.toContain("*:data-[slot=select-value]:line-clamp-1")

  await act(async () => {
    fireEvent.mouseDown(trigger)
    fireEvent.click(trigger)
  })

  const option = await screen.findByRole("option", { name: longLabel })
  const textEl = within(option).getByText(longLabel)
  expect(textEl.className).toContain("block")
  expect(textEl.className).toContain("min-w-0")
  expect(textEl.className).toContain("truncate")
}
)
