import { PostsSchema, type Post } from "../../shared/posts"

export async function listPosts(db: D1Database): Promise<Post[]> {
  const r = await db.prepare("SELECT * FROM posts ORDER BY published_at DESC").all()
  return PostsSchema.parse(r.results)
}
