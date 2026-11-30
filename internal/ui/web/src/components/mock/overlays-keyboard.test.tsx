import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react"
import { useState } from "react"
import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test"

import { CommandDialog, CommandInput, CommandItem, CommandList } from "@/components/optics/command"
import { Drawer, DrawerContent, DrawerTitle, DrawerTrigger } from "@/components/optics/drawer"
import { Dialog, DialogPopup, DialogTitle, DialogTrigger } from "@/components/optics/dialog"
import { Sheet, SheetPopup, SheetTitle, SheetTrigger } from "@/components/optics/sheet"

beforeEach(() => {
  vi.stubGlobal("ResizeObserver", class { observe() {} unobserve() {} disconnect() {} })
  Element.prototype.scrollIntoView = () => {}
})

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

// The factory's own dialogs, sheets and palette are built on these: each must close on Escape, take focus in and give
// it back to what opened it.

test("a dialog closes on Escape and focus returns to the button that opened it", async () => {
  render(
    <Dialog>
      <DialogTrigger render={<button type="button">Open dialog</button>} />
      <DialogPopup>
        <DialogTitle>Rename</DialogTitle>
        <input aria-label="Name" />
      </DialogPopup>
    </Dialog>,
  )
  const opener = screen.getByRole("button", { name: "Open dialog" })
  opener.focus()
  fireEvent.click(opener)
  const dialog = await screen.findByRole("dialog", { name: "Rename" })
  await waitFor(() => expect(dialog.contains(document.activeElement)).toBe(true))
  fireEvent.keyDown(document.activeElement!, { key: "Escape" })
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull())
  await waitFor(() => expect(document.activeElement).toBe(opener))
})

test("a sheet closes on Escape and focus returns to its trigger", async () => {
  render(
    <Sheet>
      <SheetTrigger render={<button type="button">Open sheet</button>} />
      <SheetPopup>
        <SheetTitle>Settings</SheetTitle>
        <input aria-label="Name" />
      </SheetPopup>
    </Sheet>,
  )
  const opener = screen.getByRole("button", { name: "Open sheet" })
  opener.focus()
  fireEvent.click(opener)
  const sheet = await screen.findByRole("dialog", { name: "Settings" })
  await waitFor(() => expect(sheet.contains(document.activeElement)).toBe(true))
  fireEvent.keyDown(document.activeElement!, { key: "Escape" })
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull())
  await waitFor(() => expect(document.activeElement).toBe(opener))
})

function Palette() {
  const [open, setOpen] = useState(false)
  return (
    <>
      <button type="button" onClick={() => setOpen(true)}>
        Open search
      </button>
      <CommandDialog open={open} onOpenChange={setOpen} title="Search" description="Jump to a page">
        <CommandInput placeholder="Search projects and conversations…" />
        <CommandList>
          <CommandItem>Usage</CommandItem>
        </CommandList>
      </CommandDialog>
    </>
  )
}

test("the search palette names its field, takes focus, closes on Escape and returns focus", async () => {
  render(<Palette />)
  const opener = screen.getByRole("button", { name: "Open search" })
  opener.focus()
  fireEvent.click(opener)
  const field = await screen.findByRole("combobox", { name: "Search" })
  await waitFor(() => expect(document.activeElement).toBe(field))
  fireEvent.keyDown(field, { key: "Escape" })
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull())
  await waitFor(() => expect(document.activeElement).toBe(opener))
})

test("a drawer closes on Escape and focus returns to its trigger", async () => {
  render(
    <Drawer direction="right">
      <DrawerTrigger render={<button type="button">Open drawer</button>} />
      <DrawerContent>
        <DrawerTitle>Details</DrawerTitle>
        <input aria-label="Name" />
      </DrawerContent>
    </Drawer>,
  )
  const opener = screen.getByRole("button", { name: "Open drawer" })
  opener.focus()
  fireEvent.click(opener)
  const drawer = await screen.findByRole("dialog", { name: "Details" })
  await waitFor(() => expect(drawer.contains(document.activeElement)).toBe(true))
  fireEvent.keyDown(document.activeElement!, { key: "Escape" })
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull())
  await waitFor(() => expect(document.activeElement).toBe(opener))
})
