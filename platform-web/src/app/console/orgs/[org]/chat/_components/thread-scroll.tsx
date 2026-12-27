"use client";

import { chatColumn } from "@garam/design/chat/shape.ts";
import { cn } from "@garam/design/lib/class-names";
import { useLayoutEffect, useRef } from "react";

import { useTranslator } from "@/lib/messages/locale-context";

/** How near the end, in pixels, still counts as reading the end. */
const NEAR = 48;

/**
 * The part of a conversation that scrolls. It is laid out from its end,
 * so it opens on the latest message before any script runs and stays
 * there as more is said. Somebody reading further up is left where they
 * are, until they say something themselves.
 */
export function ThreadScroll({
  latest,
  mine,
  children,
}: {
  /** The newest message shown, empty for none. */
  latest: string;
  /** Whether the reader said it. */
  mine: boolean;
  children: React.ReactNode;
}) {
  const t = useTranslator();
  const box = useRef<HTMLDivElement>(null);
  // How far from the top the reader stands; null at the end.
  const reading = useRef<number | null>(null);
  const seen = useRef(latest);
  useLayoutEffect(() => {
    const element = box.current;
    if (!element) return;
    if (seen.current !== latest) {
      seen.current = latest;
      if (mine) reading.current = null;
    }
    // Counted from the end, so 0 is the end and further up is negative.
    element.scrollTop =
      reading.current === null
        ? 0
        : reading.current - (element.scrollHeight - element.clientHeight);
  });
  return (
    <div
      ref={box}
      role="log"
      aria-label={t("chat.messages")}
      tabIndex={0}
      onScroll={({ currentTarget: element }) => {
        reading.current =
          element.scrollTop > -NEAR
            ? null
            : element.scrollTop + element.scrollHeight - element.clientHeight;
      }}
      className="flex min-h-0 flex-1 flex-col-reverse overflow-x-hidden overflow-y-auto overscroll-contain px-4 outline-none focus-visible:ring-3 focus-visible:ring-ring/50 focus-visible:ring-inset"
    >
      <div className={cn(chatColumn, "min-h-full shrink-0")}>{children}</div>
    </div>
  );
}
