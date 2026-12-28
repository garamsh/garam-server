"use client";

import { useTranslator } from "@/lib/messages/locale-context";

import { UnreadLine } from "../../../../_components/unread-line";

/** Says over a chat drawn from memory that it was not read again. */
export function ChatNotRead({ again }: { again: string }) {
  const t = useTranslator();
  return (
    <div className="relative z-10">
      <UnreadLine
        words={t("chat.notRead")}
        retry={t("shared.tryAgain")}
        again={again}
        className="absolute inset-x-2 top-2 bg-background"
      />
    </div>
  );
}
