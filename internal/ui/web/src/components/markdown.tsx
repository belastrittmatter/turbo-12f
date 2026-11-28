import { Children, memo } from "react"
import ReactMarkdown, { type Components } from "react-markdown"
import { Link } from "react-router"
import remarkGfm from "remark-gfm"

import { ScrollRegion } from "@/components/scroll-region"
import { cn } from "@/lib/utils"

const components: Components = {
  h1: ({ node: _node, className, ...props }) => (
    <h1 className={cn("font-serif mt-2 mb-4 text-4xl leading-tight tracking-tight", className)} {...props} />
  ),
  h2: ({ node: _node, className, ...props }) => (
    <h2 className={cn("mt-8 mb-3 border-b pb-2 text-lg font-semibold tracking-tight first:mt-0", className)} {...props} />
  ),
  h3: ({ node: _node, className, ...props }) => <h3 className={cn("mt-6 mb-2 text-base font-semibold", className)} {...props} />,
  h4: ({ node: _node, className, ...props }) => (
    <h4 className={cn("text-muted-foreground mt-5 mb-1.5 text-sm font-semibold uppercase tracking-wide", className)} {...props} />
  ),
  p: ({ node: _node, className, ...props }) => <p className={cn("my-3 leading-7 text-pretty", className)} {...props} />,
  ul: ({ node: _node, className, ...props }) => <ul className={cn("my-3 list-disc space-y-1.5 pl-6 marker:text-muted-foreground", className)} {...props} />,
  ol: ({ node: _node, className, ...props }) => <ol className={cn("my-3 list-decimal space-y-1.5 pl-6 marker:text-muted-foreground", className)} {...props} />,
  li: ({ node: _node, className, ...props }) => <li className={cn("leading-7 [&>ul]:my-1 [&>ol]:my-1", className)} {...props} />,
  blockquote: ({ node: _node, className, ...props }) => (
    <blockquote className={cn("text-muted-foreground my-4 border-l-2 pl-4 italic", className)} {...props} />
  ),
  hr: ({ node: _node, ...props }) => <hr className="my-8" {...props} />,
  strong: ({ node: _node, className, ...props }) => <strong className={cn("font-semibold", className)} {...props} />,
  a: ({ node: _node, href, className, children, ...props }) => {
    const style = cn("text-foreground decoration-muted-foreground/50 hover:decoration-foreground underline underline-offset-4", className)
    if (href?.startsWith("/")) {
      return (
        <Link to={href} className={style}>
          {children}
        </Link>
      )
    }
    return (
      <a href={href} className={style} target="_blank" rel="noopener noreferrer" {...props}>
        {children}
      </a>
    )
  },
  table: ({ node: _node, className, ...props }) => (
    <ScrollRegion label="Table" className="my-5 w-full rounded-lg border">
      <table className={cn("w-full border-collapse text-sm", className)} {...props} />
    </ScrollRegion>
  ),
  thead: ({ node: _node, ...props }) => <thead className="bg-muted/60" {...props} />,
  th: ({ node: _node, className, ...props }) => (
    <th className={cn("text-muted-foreground border-b px-3 py-2 text-left text-xs font-medium uppercase tracking-wide whitespace-nowrap", className)} {...props} />
  ),
  td: ({ node: _node, className, children, ...props }) => {
    const text = Children.toArray(children)
    const short = text.every((c) => typeof c === "string") && text.join("").length <= 24
    return (
      <td className={cn("border-b px-3 py-2 align-top [tr:last-child_&]:border-b-0", short && "whitespace-nowrap", className)} {...props}>
        {children}
      </td>
    )
  },
  pre: ({ node: _node, className, ...props }) => (
    <pre className={cn("bg-muted/60 my-4 overflow-x-auto rounded-lg border p-4 font-mono text-[0.8125rem] leading-6", className)} {...props} />
  ),
  code: ({ node: _node, className, children, ...props }) => {
    const block = typeof className === "string" && className.startsWith("language-")
    return (
      <code
        className={cn("font-mono", !block && "bg-muted rounded px-1.5 py-0.5 text-[0.8125em] [pre_&]:bg-transparent [pre_&]:p-0", className)}
        {...props}
      >
        {children}
      </code>
    )
  },
  img: ({ node: _node, alt, className, ...props }) => <img alt={alt ?? ""} className={cn("my-4 max-w-full rounded-lg border", className)} {...props} />,
}

const plugins = [remarkGfm]

export const Markdown = memo(function Markdown({ children, className }: { children: string; className?: string }) {
  return (
    <div className={cn("text-foreground text-[0.9375rem] break-words", className)}>
      <ReactMarkdown remarkPlugins={plugins} components={components}>
        {children}
      </ReactMarkdown>
    </div>
  )
})
