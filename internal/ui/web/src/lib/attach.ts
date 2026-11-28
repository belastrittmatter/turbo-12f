export const attachAccept = ".md,.markdown,.txt,text/markdown,text/plain"
export const attachMaxBytes = 120_000

const textFile = /\.(md|markdown|txt)$/i

export async function readAttachment(file: File): Promise<string> {
  if (!textFile.test(file.name)) throw new Error(`${file.name} is not a Markdown or text file.`)
  if (file.size > attachMaxBytes) throw new Error(`${file.name} is larger than 120 KB.`)
  const text = (await file.text()).replace(/^\uFEFF/, "").replace(/\r\n/g, "\n").trim()
  if (!text) throw new Error(`${file.name} is empty.`)
  return text
}

export function withAttachment(typed: string, attached: string): string {
  const before = typed.trimEnd()
  return before ? `${before}\n\n${attached}` : attached
}
