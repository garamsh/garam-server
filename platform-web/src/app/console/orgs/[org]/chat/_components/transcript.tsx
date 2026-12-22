"use client";

import { Fragment } from "react";

import { useTimeZone } from "@/hooks/use-time-zone";
import { clockOf, dayName, dayOf } from "@/lib/chat-time";
import { formatTime } from "@/lib/format-time";
import { useLocale, useTranslator } from "@/lib/messages/locale-context";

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
  return (
    <ol className="flex flex-col gap-4.5">
      {messages.map((message, index) => {
        const before = messages[index - 1];
        const opensDay =
          !before ||
          dayOf(before.sentAt, timeZone) !== dayOf(message.sentAt, timeZone);
        const time = (
          <time
            dateTime={message.sentAt}
            title={formatTime(message.sentAt, { locale, timeZone })?.absolute}
            className="shrink-0 text-caption text-muted-foreground"
          >
            {clockOf(message.sentAt, timeZone)}
          </time>
        );
        return (
          <Fragment key={message.id}>
            {opensDay && (
              <li className="text-center text-caption text-muted-foreground">
                {dayName(message.sentAt, {
                  now: read.now,
                  timeZone,
                  locale,
                  t,
                })}
              </li>
            )}
            {message.mine ? (
              <li
                tabIndex={-1}
                className="outline-none group/said relative ml-auto flex max-w-4/5 min-w-0 flex-col items-end gap-1"
              >
                <span className="sr-only">{t("chat.you")}</span>
                <div className="max-w-full rounded-2xl rounded-br-sm bg-muted px-3 py-2 wrap-anywhere">
                  {message.body}
                </div>
                {time}
                <Actions className="[&>div>[aria-haspopup]]:top-0.5 [&>div>[aria-haspopup]]:right-full [&>div>[aria-haspopup]]:mr-1">
                  <MessageTasks id={message.id} body={message.text} />
                </Actions>
              </li>
            ) : (
              <li
                tabIndex={-1}
                className="outline-none group/said relative flex min-w-0 gap-2.5"
              >
                <ChatMark grn={message.sender} name={message.name} size={32} />
                <div className="flex min-w-0 flex-1 flex-col gap-0.5">
                  <p className="flex min-w-0 items-baseline gap-2 pr-11">
                    <span className="truncate font-semibold">
                      {message.name}
                    </span>
                    {time}
                  </p>
                  <div className="min-w-0 wrap-anywhere">{message.body}</div>
                  <Actions className="[&>div>[aria-haspopup]]:-top-1 [&>div>[aria-haspopup]]:right-0 touch:[&>div>[aria-haspopup]]:-top-3">
                    <MessageTasks id={message.id} body={message.text} />
                  </Actions>
                </div>
              </li>
            )}
            {message.after}
          </Fragment>
        );
      })}
    </ol>
  );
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
