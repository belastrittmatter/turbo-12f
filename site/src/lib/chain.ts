import { createHash } from "node:crypto"
import { LOG } from "./factory-script"

const GENESIS = "0".repeat(64)

export function buildChain() {
  let prev = GENESIS
  return LOG.map((e, i) => {
    const hash = createHash("sha256").update(`${prev}\n${i + 1}\n${e.text}`).digest("hex")
    const link = { prev, hash }
    prev = hash
    return link
  })
}
