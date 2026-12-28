"use client";

import { Markdown } from "@garam/design/components/markdown";
import type { CoworkPerson, CoworkRoomMessage } from "@/features/orgs";
import { useLocale, useTranslator } from "@/lib/messages/locale-context";

/**
 * What was said in a chat room (ADR-0293), the oldest first, read only.
 * `messages` is null where they could not be read.
 */
export function RoomMessages({
  messages,
  people,
  timeZone,
}: {
  messages: CoworkRoomMessage[] | null;
  people: CoworkPerson[];
  timeZone: string;
}) {
  const t = useTranslator();
  const locale = useLocale();
  if (messages === null) {
    return (
      <p role="alert" className="text-sm text-muted-foreground">
        {t("cowork.room.unread")}
      </p>
    );
  }
  if (messages.length === 0) {
    return (
      <p className="text-sm text-muted-foreground">{t("cowork.room.empty")}</p>
    );
  }
  const names = new Map(people.map((p) => [p.id, p.name]));
  const when = new Intl.DateTimeFormat(locale, {
    dateStyle: "medium",
    timeStyle: "short",
    timeZone,
  });
  return (
    <ol aria-label={t("cowork.room.messages")} className="flex flex-col gap-4">
      {messages.map((said) => (
        <li key={said.id} className="flex min-w-0 flex-col gap-1">
          <p className="flex flex-wrap items-baseline gap-x-2 text-sm">
            <span className="font-medium">
              {names.get(said.sender) || t("people.formerMember")}
            </span>
            <time
              dateTime={said.sentAt}
              className="text-xs text-muted-foreground"
            >
              {when.format(new Date(said.sentAt))}
            </time>
          </p>
          <Markdown copyLabel={t("shared.copyCode")} text={said.body} />
        </li>
      ))}
    </ol>
  );
}
