"use client";

import { MessageSquareTextIcon } from "lucide-react";
import { usePathname } from "next/navigation";
import { useCallback } from "react";
import { DocsChatPanel, formatModelLabel } from "@/components/docs-chat-panel";
import { useDocsChatContext } from "@/components/docs-chat-provider";
import {
  Popover,
  PopoverContent,
  PopoverDescription,
  PopoverTitle,
  PopoverTrigger,
} from "@/components/optics/popover";
import {
  Sheet,
  SheetDescription,
  SheetPopup,
  SheetTitle,
  SheetTrigger,
} from "@/components/optics/sheet";
import { useIsMobile } from "@/hooks/use-mobile";

export function DocsChatBubble() {
  const isMobile = useIsMobile();
  const pathname = usePathname();
  const {
    open,
    setOpen,
    turns,
    input,
    setInput,
    backendStatus,
    requestState,
    submitQuestion,
    handleStop,
    handleRetry,
    handleClear,
    refreshStatus,
  } = useDocsChatContext();

  const handleClose = useCallback(() => {
    setOpen(false);
  }, [setOpen]);

  const handleNavigate = useCallback(() => {
    if (isMobile) {
      setOpen(false);
    }
  }, [isMobile, setOpen]);

  if (pathname?.startsWith("/chat")) {
    return null;
  }

  const activeModelName = formatModelLabel(
    requestState.kind === "streaming" && requestState.model
      ? requestState.model
      : backendStatus.kind === "ready"
        ? backendStatus.status.model
        : undefined,
  );
  const pageCountSuffix =
    backendStatus.kind === "ready" ? ` · ${backendStatus.status.pages} pages` : "";
  const subtitleText = `Docs only · ${activeModelName}${pageCountSuffix}`;

  const triggerButton = (
    <button
      type="button"
      aria-label="Ask turbo-12f docs"
      className="bg-primary text-primary-foreground focus-visible:ring-ring/50 fixed right-4 bottom-4 z-40 inline-flex h-12 w-12 cursor-pointer items-center justify-center gap-2 rounded-full shadow-lg outline-none transition-[transform,filter] hover:brightness-110 focus-visible:ring-4 active:scale-95 motion-reduce:transition-none sm:h-10 sm:w-auto sm:pr-3 sm:pl-3.5"
    />
  );

  const triggerContent = (
    <>
      <MessageSquareTextIcon className="size-4 shrink-0 sm:size-4" aria-hidden />
      <span className="hidden text-xs font-medium sm:inline">Ask AI</span>
      <kbd className="hidden rounded border border-current/25 bg-current/10 px-1.5 py-0.5 font-mono text-[0.625rem] leading-none text-primary-foreground md:inline">
        ⌘I
      </kbd>
    </>
  );

  const panelProps = {
    variant: "compact" as const,
    pathname,
    expandHref: "/chat",
    turns,
    requestState,
    backendStatus,
    input,
    onInputChange: setInput,
    onSubmitQuestion: submitQuestion,
    onStop: handleStop,
    onRetry: handleRetry,
    onClear: handleClear,
    onClose: handleClose,
    onRefreshStatus: refreshStatus,
    onNavigate: handleNavigate,
  };

  if (isMobile) {
    return (
      <Sheet open={open} onOpenChange={setOpen}>
        <SheetTrigger render={triggerButton}>{triggerContent}</SheetTrigger>
        <SheetPopup
          side="bottom"
          showCloseButton={false}
          className="h-[85dvh] gap-0 overflow-hidden rounded-t-2xl p-0"
        >
          <DocsChatPanel
            title={<SheetTitle className="text-sm font-semibold">Docs assistant</SheetTitle>}
            subtitle={
              <SheetDescription className="text-xs text-muted-foreground">
                {subtitleText}
              </SheetDescription>
            }
            {...panelProps}
          />
        </SheetPopup>
      </Sheet>
    );
  }

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger render={triggerButton}>{triggerContent}</PopoverTrigger>
      <PopoverContent
        side="top"
        align="end"
        sideOffset={10}
        className="h-[min(42rem,calc(100dvh-5.5rem))] w-[min(30rem,calc(100vw-2rem))] gap-0 overflow-hidden rounded-2xl border border-border p-0 shadow-[0_20px_50px_-12px_rgba(29,33,47,0.22)] dark:shadow-[0_20px_50px_-12px_rgba(0,0,0,0.6)]"
      >
        <DocsChatPanel
          title={<PopoverTitle className="text-sm font-semibold">Docs assistant</PopoverTitle>}
          subtitle={
            <PopoverDescription className="text-xs text-muted-foreground">
              {subtitleText}
            </PopoverDescription>
          }
          {...panelProps}
        />
      </PopoverContent>
    </Popover>
  );
}
