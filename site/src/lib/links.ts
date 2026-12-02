export const links = {
  app: "https://app.cone-orgs.ggff.net",
  signIn: "https://app.cone-orgs.ggff.net/api/signin/github",
  docs: "https://docs.cone-orgs.ggff.net",
  llms: "https://docs.cone-orgs.ggff.net/llms.txt",
  design: "https://design.turbo-12f.ggff.net",
  github: "https://github.com/cone-labs/turbo-12f",
  issues: "https://github.com/cone-labs/turbo-12f/issues",
  license: "https://github.com/cone-labs/turbo-12f/blob/main/LICENSE",
  site: "https://turbo-12f.ggff.net",
} as const

export const doc = (slug: string) => `${links.docs}/docs/${slug}`

export const designPage = (path: string) => `${links.design}/${path}`
