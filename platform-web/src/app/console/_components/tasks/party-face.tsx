"use client";

import { StatusFace } from "@garam/design/components/status-mark";

import type { FaceStatus } from "@/features/orgs";
import { useTranslator } from "@/lib/messages/locale-context";

const WORD = {
  online: "people.presence.online",
  offline: "people.presence.offline",
  working: "chat.working",
} as const;

/** A row's face with how its party stands (ADR-0398), where known. */
export function PartyFace({
  status,
  bot,
  children,
}: {
  status?: FaceStatus;
  bot: boolean;
  children: React.ReactNode;
}) {
  const t = useTranslator();
  if (!status) return children;
  // Away is drawn as online, and only a bot is ever at work.
  const shown =
    status === "away" || (!bot && status === "working") ? "online" : status;
  return (
    <StatusFace
      {...(bot
        ? { kind: "bot", status: shown }
        : {
            kind: "person",
            status: shown === "working" ? "online" : shown,
          })}
      size={36}
      label={t(WORD[shown])}
    >
      {children}
    </StatusFace>
  );
}
