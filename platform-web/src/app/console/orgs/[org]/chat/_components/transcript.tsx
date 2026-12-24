"use client";

import { useTimeZone } from "@/hooks/use-time-zone";
import { clockOf, dayName, dayOf } from "@/lib/chat-time";
import { formatTime } from "@/lib/format-time";
import { useLocale, useTranslator } from "@/lib/messages/locale-context";
import {
  type ChatLine,
  ChatTranscript,
} from "@garam/design/chat/transcript.tsx";

import { ChatMark, type ReadAt } from "../../../../_components/chat-rows";
import {
  MessageCards,
  MessageMenu,
  useMessageMenu,
} from "../../../../_components/tasks/chat-tasks";

/** One message as the transcript draws it. */
export type Said = {
  id: string;
  sender: string;
  name: string;
  mine: boolean;
  sentAt: string;
  /** What was written, and as it is drawn. */
  text: string;
  body: React.ReactNode;
  /** The list item that stands under it, where it has no answer. */
  after?: React.ReactNode;
};

/**
 * What a conversation holds, the oldest first: the reader's own words in
 * a bubble at the right, anyone else's at the left, under their face and
 * name in a team's. A time is the clock alone, and days are named above
 * their first messages once an earlier day's is among them, both in the
 * reader's zone.
 */
export function Transcript({
  messages,
  read,
  direct,
}: {
  messages: readonly Said[];
  read: ReadAt;
  /** Whether the chat is of two. */
  direct: boolean;
}) {
  const t = useTranslator();
  const locale = useLocale();
  const timeZone = useTimeZone(read.timeZone);
  const menu = useMessageMenu();
  const today = dayOf(read.now, timeZone);
  const lines = messages.map((message): ChatLine => {
    return {
      id: message.id,
      mine: message.mine,
      name: message.name,
      said: message.mine ? t("chat.you") : undefined,
      face: message.mine ? undefined : (
        <ChatMark grn={message.sender} name={message.name} size={32} />
      ),
      sentAt: message.sentAt,
      time: clockOf(message.sentAt, timeZone),
      title: formatTime(message.sentAt, { locale, timeZone })?.absolute,
      dayKey: dayOf(message.sentAt, timeZone),
      day: dayName(message.sentAt, { now: read.now, timeZone, locale, t }),
      today: dayOf(message.sentAt, timeZone) === today,
      // The words take their line's height from the transcript.
      body: <div className="[&>div]:leading-[inherit]">{message.body}</div>,
      menu: menu && (
        <MessageMenu
          id={message.id}
          body={message.text}
          sentAt={message.sentAt}
        />
      ),
      under: <MessageCards id={message.id} />,
      after: message.after,
      text: message.text,
    };
  });
  // No name of its own: the scrolling region around it is "Messages".
  return (
    <ChatTranscript
      lines={lines}
      direct={direct}
      copy={{
        label: t("chat.copy"),
        write: (text) => navigator.clipboard.writeText(text),
      }}
    />
  );
}
