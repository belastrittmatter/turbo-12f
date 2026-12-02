import { create } from "zustand"

/**
 * Whether the Feedback dialog is open, and the message of the card it was opened from ("Report a problem" on an error).
 * `mounted` is true while the app shell (the only place the dialog lives) is on screen: a card outside it has nothing to open.
 */
type FeedbackDialogState = {
  open: boolean
  mounted: boolean
  detail: string
  show: (detail?: string) => void
  hide: () => void
  setMounted: (mounted: boolean) => void
}

export const useFeedbackDialog = create<FeedbackDialogState>((set) => ({
  open: false,
  mounted: false,
  detail: "",
  show: (detail = "") => set({ open: true, detail }),
  hide: () => set({ open: false }),
  setMounted: (mounted) => set({ mounted }),
}))
