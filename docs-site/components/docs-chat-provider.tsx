"use client";

import { usePathname } from "next/navigation";
import { createContext, useContext, useEffect, type ReactNode } from "react";
import { useDocsChat } from "@/hooks/use-docs-chat";

type DocsChatContextValue = ReturnType<typeof useDocsChat>;

const DocsChatContext = createContext<DocsChatContextValue | null>(null);

function isEditableTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) {
    return false;
  }
  const tagName = target.tagName;
  return (
    tagName === "INPUT" ||
    tagName === "TEXTAREA" ||
    tagName === "SELECT" ||
    target.isContentEditable
  );
}

export function DocsChatProvider({ children }: { children: ReactNode }) {
  const pathname = usePathname();
  const isChatPage = Boolean(pathname?.startsWith("/chat"));
  const chat = useDocsChat(pathname, { autoCheckStatus: isChatPage });

  useEffect(() => {
    if (isChatPage) {
      return;
    }
    const handleKeyDown = (event: KeyboardEvent) => {
      if (
        (event.metaKey || event.ctrlKey) &&
        !event.altKey &&
        event.key.toLowerCase() === "i" &&
        !isEditableTarget(event.target)
      ) {
        event.preventDefault();
        chat.setOpen((previous) => !previous);
      }
    };
    window.addEventListener("keydown", handleKeyDown);
    return () => window.removeEventListener("keydown", handleKeyDown);
  }, [chat.setOpen, isChatPage]);

  return <DocsChatContext.Provider value={chat}>{children}</DocsChatContext.Provider>;
}

export function useDocsChatContext(): DocsChatContextValue {
  const context = useContext(DocsChatContext);
  if (!context) {
    throw new Error("useDocsChatContext must be used inside DocsChatProvider");
  }
  return context;
}
