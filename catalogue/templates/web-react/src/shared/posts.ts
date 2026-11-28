import { z } from "zod"

const PostSchema = z.looseObject({
  slug: z.string().min(1),
  title: z.string().min(1),
  body_md: z.string(),
  tags: z.string(),
  published_at: z.string().min(1).refine((value) => !Number.isNaN(Date.parse(value))),
})

export const PostsSchema = z.array(PostSchema)

export type Post = z.infer<typeof PostSchema>
