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
import { MessageTasks } from "../../../../_components/tasks/chat-tasks";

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
 * a bubble at the right, anyone else's at the left under their face and
 * name. A time is the clock alone, and a day is named once above its
 * first message, both in the reader's zone.
 */
export function Transcript({
  messages,
  read,
}: {
  messages: readonly Said[];
  read: ReadAt;
}) {
  const t = useTranslator();
  const locale = useLocale();
  const timeZone = useTimeZone(read.timeZone);
  const lines = messages.map((message): ChatLine => {
    const actions = (className: string) => (
      <Actions className={className}>
        <MessageTasks id={message.id} body={message.text} />
      </Actions>
    );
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
      body: message.body,
      under: actions(
        message.mine
          ? "[&>div>[aria-haspopup]]:top-0.5 [&>div>[aria-haspopup]]:right-full [&>div>[aria-haspopup]]:mr-1"
          : "[&>div>[aria-haspopup]]:-top-1 [&>div>[aria-haspopup]]:right-0 touch:[&>div>[aria-haspopup]]:-top-3",
      ),
      after: message.after,
    };
  });
  // No name of its own: the scrolling region around it is "Messages".
  return <ChatTranscript lines={lines} />;
}

/**
 * A message's tasks: the cards of those made from it stand under it, and
 * the button that makes one is laid over the message's corner, shown
 * while a pointer is on the message, or it was tapped or holds the
 * keyboard's focus.
 */
function Actions({
  className,
  children,
}: {
  className: string;
  children: React.ReactNode;
}) {
  return (
    <div
      className={`contents [&>div>[aria-haspopup]]:pointer-events-none [&>div>[aria-haspopup]]:absolute [&>div>[aria-haspopup]]:opacity-0 group-focus-within/said:[&>div>[aria-haspopup]]:pointer-events-auto group-focus-within/said:[&>div>[aria-haspopup]]:opacity-100 group-hover/said:[&>div>[aria-haspopup]]:pointer-events-auto group-hover/said:[&>div>[aria-haspopup]]:opacity-100 [&>div>[aria-haspopup]]:data-[state=open]:opacity-100 touch:[&>div>[aria-haspopup]]:size-11 ${className}`}
    >
      {children}
    </div>
  );
}
