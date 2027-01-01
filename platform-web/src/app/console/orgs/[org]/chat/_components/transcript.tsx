"use client";

import { useTimeZone } from "@/hooks/use-time-zone";
import { clockOf, dayName, dayOf } from "@/lib/chat-time";
import { formatTime } from "@/lib/format-time";
import { useLocale, useTranslator } from "@/lib/messages/locale-context";
import { plainText } from "@garam/design/components/markdown";
import { quoteOf } from "@garam/design/chat/quote.tsx";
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
import { useReplying } from "./reply";
import { TurnCards } from "./turn-cards";
import type { ChatCard } from "@/features/orgs";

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
  /** The message it replies to, and what the server says of that one. */
  repliedTo?: string;
  quoted?: {
    sender: string;
    body: string;
    again: boolean;
    quoted?: { sender: string; body: string };
  };
  /** What the writer of the message `quoted` has it quote is called. */
  quotedName?: string;
  /** What the bot's task failed for, drawn under what it had said. */
  failed?: React.ReactNode;
  /** The cards of the turn drawn under it. */
  cards?: readonly ChatCard[];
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
  replies,
  asker,
}: {
  messages: readonly Said[];
  read: ReadAt;
  /** Whether the chat is of two. */
  direct: boolean;
  /** Whether the reader may write here, and so reply. */
  replies: boolean;
  /** What the other one is called, who asks with the cards. */
  asker: string;
}) {
  const t = useTranslator();
  const locale = useLocale();
  const timeZone = useTimeZone(read.timeZone);
  const menu = useMessageMenu();
  const today = dayOf(read.now, timeZone);
  const { quote } = useReplying();
  const byId = new Map(messages.map((message) => [message.id, message]));
  // What the reader's own message quotes. An answer replies to the
  // message it answers, which is not a quote.
  const quoted = (message: Said): ChatLine["quote"] => {
    if (!message.mine) return undefined;
    const said = quoteOf({ ...message, body: message.text }, (id) => {
      const found = byId.get(id);
      return found && { ...found, body: found.text };
    });
    if (said === "unknown") return { text: t("chat.quoteUnknown") };
    if (!said) return undefined;
    const author = "name" in said ? said.name : message.quotedName;
    return { author, text: plainText(said.body) };
  };
  const lines = messages.map((message): ChatLine => {
    return {
      quote: quoted(message),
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
      under: (
        <>
          {message.failed}
          {message.cards && <TurnCards cards={message.cards} asker={asker} />}
          <MessageCards id={message.id} />
        </>
      ),
      after: message.after,
      text: message.text,
    };
  });
  // No name of its own: the scrolling region around it is "Messages".
  return (
    <ChatTranscript
      lines={lines}
      direct={direct}
      reply={
        replies
          ? {
              label: t("chat.reply"),
              start: (id) => {
                const said = byId.get(id);
                if (said)
                  quote({ id, author: said.name, text: plainText(said.text) });
              },
            }
          : undefined
      }
      copy={{
        label: t("chat.copy"),
        write: (text) => navigator.clipboard.writeText(text),
      }}
    />
  );
}
