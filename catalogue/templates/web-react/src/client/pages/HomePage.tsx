import { useEffect, useState } from "react"
import NumberFlow from "@number-flow/react"
import { ArrowDown, FileText, Link2 } from "lucide-react"

import { BlurFade } from "@/client/components/effects/blur-fade"
import { GridPattern } from "@/client/components/effects/grid-pattern"
import { TextAnimate } from "@/client/components/effects/text-animate"
import { Badge } from "@/client/components/optics/badge"
import { Button } from "@/client/components/optics/button"
import { Card, CardContent, CardFooter, CardHeader } from "@/client/components/optics/card"
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/client/components/optics/empty"
import { Skeleton } from "@/client/components/optics/skeleton"
import { toast } from "@/client/components/optics/sonner"
import { PostsSchema, type Post } from "@/shared/posts"
import { site } from "@/shared/site"

type PostsState = { status: "loading" } | { status: "ready"; posts: Post[] } | { status: "error" }

const dateFormat = new Intl.DateTimeFormat("en", { dateStyle: "medium", timeZone: "UTC" })

function usePosts(): PostsState {
  const [state, setState] = useState<PostsState>({ status: "loading" })
  useEffect(() => {
    const controller = new AbortController()
    void fetch("/api/posts", { signal: controller.signal })
      .then(async (res) => {
        if (!res.ok) throw new Error(res.statusText)
        const parsed = PostsSchema.safeParse(await res.json())
        if (!parsed.success) throw new Error("Invalid posts response")
        return parsed.data
      })
      .then((posts) => {
        if (!controller.signal.aborted) setState({ status: "ready", posts })
      })
      .catch(() => {
        if (!controller.signal.aborted) setState({ status: "error" })
      })
    return () => controller.abort()
  }, [])
  return state
}

function splitLastWord(text: string): [string, string] {
  const trimmed = text.trim()
  const at = trimmed.lastIndexOf(" ")
  return at === -1 ? ["", trimmed] : [trimmed.slice(0, at + 1), trimmed.slice(at + 1)]
}

function tagsOf(post: Post): string[] {
  return post.tags
    .split(",")
    .map((tag) => tag.trim())
    .filter((tag) => tag !== "")
}

async function shareLink() {
  try {
    await navigator.clipboard.writeText(window.location.href)
    toast({ type: "success", title: "Link copied", description: "Paste it anywhere to share this page." })
  } catch {
    toast({ type: "error", title: "Could not copy the link", description: window.location.href })
  }
}

function PostCard({ post }: { post: Post }) {
  const tags = tagsOf(post)
  return (
    <Card className="h-full gap-5 pb-0 transition-shadow hover:shadow-md hover:shadow-black/5">
      <CardHeader className="px-5">
        <h3 className="text-2xl leading-tight break-words">{post.title}</h3>
      </CardHeader>
      {tags.length > 0 && (
        <CardContent className="flex flex-wrap gap-1.5 px-5">
          {tags.map((tag) => (
            <Badge key={tag} variant="outline">
              {tag}
            </Badge>
          ))}
        </CardContent>
      )}
      <CardFooter background className="mt-auto mb-0 justify-between px-5!">
        <time dateTime={post.published_at} className="text-muted-foreground font-mono text-xs tabular-nums">
          {dateFormat.format(new Date(post.published_at))}
        </time>
      </CardFooter>
    </Card>
  )
}

function PostList({ state }: { state: PostsState }) {
  if (state.status === "loading") {
    return (
      <div className="grid gap-4 sm:grid-cols-2" aria-busy="true" aria-label="Loading posts">
        {[0, 1].map((i) => (
          <div key={i} className="ring-foreground/10 space-y-4 rounded-lg p-5 ring-1">
            <Skeleton className="h-6 w-3/4" />
            <Skeleton className="h-4 w-1/3" />
            <Skeleton className="h-3 w-1/4" />
          </div>
        ))}
      </div>
    )
  }
  if (state.status === "error" || state.posts.length === 0) {
    const failed = state.status === "error"
    return (
      <Empty className="border py-14">
        <EmptyHeader>
          <EmptyMedia variant="icon">
            <FileText />
          </EmptyMedia>
          <EmptyTitle className="text-base">{failed ? "Posts are unavailable" : "No posts yet"}</EmptyTitle>
          <EmptyDescription className="text-sm">
            {failed ? "They could not be loaded right now. Please try again shortly." : "New posts will show up here once they are published."}
          </EmptyDescription>
        </EmptyHeader>
      </Empty>
    )
  }
  return (
    <ul className="grid gap-4 sm:grid-cols-2">
      {state.posts.map((post, i) => (
        <li key={post.slug}>
          <BlurFade delay={0.08 * i} className="h-full">
            <PostCard post={post} />
          </BlurFade>
        </li>
      ))}
    </ul>
  )
}

export function HomePage() {
  const state = usePosts()
  const count = state.status === "ready" ? state.posts.length : 0
  const [lead, highlight] = splitLastWord(site.description)
  return (
    <>
      <section className="relative overflow-hidden border-b px-4 pt-16 pb-14 sm:px-10 sm:pt-24 sm:pb-20">
        <GridPattern
          width={44}
          height={44}
          className="fill-transparent stroke-foreground/[0.07] [mask-image:radial-gradient(ellipse_70%_90%_at_50%_0%,black,transparent)]"
        />
        <div className="relative">
          <h1 className="max-w-3xl">
            <TextAnimate as="span" by="word" animation="blurInUp" duration={0.6} startOnView={false} once accessible={false}>
              {lead}
            </TextAnimate>
            <em>
              <TextAnimate as="span" by="text" animation="blurIn" delay={0.45} duration={0.6} startOnView={false} once accessible={false}>
                {highlight}
              </TextAnimate>
            </em>
          </h1>
          <div className="mt-9 flex flex-wrap items-center gap-2">
            <Button size="lg" className="h-9 px-4 text-sm" nativeButton={false} render={<a href="#posts" />}>
              Read the latest
              <ArrowDown />
            </Button>
            <Button size="lg" variant="outline" className="h-9 px-4 text-sm" onClick={() => void shareLink()}>
              <Link2 />
              Copy link
            </Button>
          </div>
          <p className="mt-12 flex items-baseline gap-3">
            <span className="font-mono text-4xl leading-none tracking-tight tabular-nums">
              <NumberFlow value={count} />
            </span>
            <span className="text-muted-foreground text-sm">{count === 1 ? "post published" : "posts published"}</span>
          </p>
        </div>
      </section>
      <section id="posts" aria-labelledby="posts-heading" className="scroll-mt-20 px-4 py-14 sm:px-10 sm:py-20">
        <div className="mb-8 flex items-end justify-between gap-4">
          <h2 id="posts-heading">
            Latest <em>posts</em>
          </h2>
          <span className="text-muted-foreground hidden text-sm sm:inline">Newest first</span>
        </div>
        <PostList state={state} />
      </section>
    </>
  )
}
