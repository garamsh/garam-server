// One chat: what was said in it, and the box a message is written in.
// Where a state keeps the owner from writing, a box says why instead.

import { useEffect, useRef, useState } from "react";

import { ArrowLeft, Check, LoaderCircle } from "lucide-react";

import { Refusal } from "@garam/remote-ts/refusal";

import { MessageBox } from "@garam/design/chat/message-box.tsx";
import { chatColumn } from "@garam/design/chat/shape.ts";
import {
  ChatTranscript,
  type ChatLine,
} from "@garam/design/chat/transcript.tsx";
import { useCopy } from "@garam/design/hooks/use-copy";
import { BotAvatar } from "@garam/design/components/bot-avatar";
import { Markdown } from "@garam/design/components/markdown";
import { parseBotLook } from "@garam/design/lib/bot-look";
import { Button } from "@garam/design/ui/button";

import { OUTLINE } from "./card";
import type { Bot, Chat } from "./lists";
import type { Written } from "./outbox";
import type { Reading } from "./reading";
import type { Words } from "./words";
import { when } from "./when";

function face(bot: Bot | undefined, id: string, size: number) {
  return (
    <BotAvatar
      botId={bot?.id ?? id}
      look={bot?.look ? parseBotLook(bot.look, bot.id) : undefined}
      size={size}
    />
  );
}

export type Writing = {
  /** Its computer, or garam, cannot be reached now. */
  held: boolean;
  /** The words of this chat that are not yet among its items. */
  written: Written[];
  /** What is in the box, kept while another chat is open. */
  draft: string;
  onDraft: (text: string) => void;
  /** Says the text, and throws where it did not go anywhere. */
  onSend: (text: string) => Promise<void>;
  onTakeBack: (id: string) => void;
  onSendAgain: (one: Written) => void;
  onDiscard: (id: string) => void;
};

/** What keeps the owner from writing here. */
export type Box = { title: string; text: string; reconnect?: () => void };

export function Conversation({
  words,
  reading,
  chat,
  bots,
  state,
  box,
  writing,
  now,
  onBack,
}: {
  words: Words;
  reading: Reading | undefined;
  chat: Chat | undefined;
  bots: Map<string, Bot> | undefined;
  /** The computer's state, said under the bot's name. */
  state: string | undefined;
  box: Box | undefined;
  writing: Writing;
  now: number;
  onBack: () => void;
}) {
  const bot = bots?.get(chat?.bots?.[0] ?? "");
  // Of a chat that was dropped only the computer's state is left to say.
  const name = bot?.name ?? chat?.title ?? state ?? "";
  const under = chat ? (state ?? (bot ? chat.title : undefined)) : undefined;
  const group = (chat?.bots?.length ?? 0) > 1;
  const items = reading?.pages.shown() ?? [];
  const lang = document.documentElement.lang || undefined;

  // The end stays in view unless the person has gone up from it.
  const scroll = useRef<HTMLDivElement>(null);
  const atEnd = useRef(true);
  const last = items.at(-1);
  const { written } = writing;
  useEffect(() => {
    const el = scroll.current;
    if (el && atEnd.current) el.scrollTop = el.scrollHeight;
  }, [last?.key, last?.text, written.length]);

  const [sending, setSending] = useState(false);
  const [failed, setFailed] = useState<string>();
  const send = async () => {
    const text = writing.draft.trim();
    if (!text || sending) return;
    setSending(true);
    setFailed(undefined);
    try {
      await writing.onSend(text);
      writing.onDraft("");
      atEnd.current = true;
    } catch (error) {
      const long = error instanceof Refusal && error.reason === "size";
      setFailed(long ? words.tooLong : words.notSaid);
    }
    setSending(false);
  };

  const lines: ChatLine[] = [];
  for (const item of items) {
    const at = item.at ?? 0;
    const mine = item.from === "owner";
    const of = bots?.get(item.from ?? "");
    // A message of no words is a card or a work, which are not drawn yet.
    if (!item.line && !item.text && item.state !== "taken_back") continue;
    lines.push({
      id: item.key,
      note: item.line !== undefined,
      mine,
      name: of?.name ?? name,
      face: face(of, item.from ?? item.key, 28),
      sentAt: new Date(at).toISOString(),
      time: when(at, at, words),
      dayKey: item.line
        ? (lines.at(-1)?.dayKey ?? "")
        : new Date(at).toDateString(),
      day: new Intl.DateTimeFormat(lang, { dateStyle: "long" }).format(at),
      today: item.line
        ? (lines.at(-1)?.today ?? true)
        : new Date(at).toDateString() === new Date(now).toDateString(),
      text: item.line ? undefined : item.text,
      body: item.line ? (
        words.staysOnHost
      ) : mine ? (
        <span className="whitespace-pre-wrap">{item.text}</span>
      ) : (
        <Markdown text={item.text ?? ""} copyLabel={words.copy} />
      ),
      under: item.cut ? (
        <button
          type="button"
          className="min-h-11 text-[14px] underline underline-offset-4"
          onClick={() => reading!.more(item.key)}
        >
          {words.readMore}
        </button>
      ) : item.state === "taken_back" ? (
        <p className="text-caption text-muted-foreground">{words.takenBack}</p>
      ) : undefined,
    });
  }

  for (const one of written) {
    lines.push({
      id: one.id,
      mine: true,
      name: "",
      sentAt: "",
      time: "",
      dayKey: lines.at(-1)?.dayKey ?? "",
      day: lines.at(-1)?.day ?? "",
      today: lines.at(-1)?.today ?? true,
      body: <span className="whitespace-pre-wrap">{one.text}</span>,
      under: (
        <Under
          words={words}
          one={one}
          writing={writing}
          box={!!box}
          gone={!chat || !!reading?.gone}
        />
      ),
    });
  }

  return (
    <section aria-label={name} className="flex min-h-0 min-w-0 flex-1 flex-col">
      <header className="flex min-h-15 shrink-0 items-center gap-2 border-b px-3">
        <Button
          variant="ghost"
          size="icon"
          className="size-11 md:hidden"
          aria-label={words.back}
          onClick={onBack}
        >
          <ArrowLeft aria-hidden />
        </Button>
        {chat && face(bot, chat.id, 36)}
        <div className="min-w-0">
          <h1 className="truncate font-semibold">
            <bdi>{name}</bdi>
          </h1>
          {under && (
            <p className="truncate text-[13px] text-muted-foreground">
              <bdi>{under}</bdi>
            </p>
          )}
        </div>
      </header>
      <div
        ref={scroll}
        className="min-h-0 flex-1 overflow-y-auto px-4"
        onScroll={({ currentTarget: el }) => {
          atEnd.current = el.scrollHeight - el.scrollTop - el.clientHeight < 40;
        }}
      >
        <div className={chatColumn}>
          {reading?.pages.before !== undefined && (
            <Button
              variant="outline"
              className={`${OUTLINE} h-11 self-center`}
              onClick={() => reading.older()}
            >
              {words.older}
            </Button>
          )}
          {reading?.gone ? (
            <p role="status" className="text-center text-muted-foreground">
              {words.chatGone}
            </p>
          ) : (
            !reading?.loaded &&
            !box && (
              <p className="flex items-center justify-center gap-2 text-muted-foreground">
                <LoaderCircle aria-hidden className="size-4 animate-spin" />
                {words.loading}
              </p>
            )
          )}
          <ChatTranscript
            label={name}
            lines={lines}
            direct={!group}
            copy={{
              label: words.copy,
              write: (text) => navigator.clipboard.writeText(text),
            }}
          />
        </div>
      </div>
      {!box && chat && !reading?.gone && (
        <form
          className="mx-3 mb-3 shrink-0"
          onSubmit={(event) => {
            event.preventDefault();
            void send();
          }}
        >
          {failed && (
            <p role="alert" className="mb-1 text-[14px] text-destructive">
              {failed}
            </p>
          )}
          <MessageBox
            aria-label={words.message}
            placeholder={words.message}
            value={writing.draft}
            // Cleared once it is said, so nothing is typed meanwhile.
            readOnly={sending}
            onChange={(event) => writing.onDraft(event.target.value)}
            send={{
              label: words.send,
              title: words.send,
              disabled: sending || !writing.draft.trim(),
            }}
          />
        </form>
      )}
      {box && (
        <div
          role="status"
          className="mx-3 mb-3 flex shrink-0 flex-col items-start gap-1 rounded-[14px] border bg-muted px-4 py-3 text-[14px]"
        >
          <p className="font-semibold">{box.title}</p>
          <p className="text-muted-foreground">{box.text}</p>
          {box.reconnect && (
            <Button
              variant="outline"
              className={`${OUTLINE} mt-2 h-11`}
              onClick={box.reconnect}
            >
              {words.reconnect}
            </Button>
          )}
        </div>
      )}
    </section>
  );
}

// What is said under words that no computer has shown yet.
function Under({
  words,
  one,
  writing,
  box,
  gone,
}: {
  words: Words;
  one: Written;
  writing: Writing;
  /** Nothing can be written here now. */
  box: boolean;
  /** The chat is no longer there to be written to. */
  gone: boolean;
}) {
  const act = "min-h-11 px-1 underline underline-offset-4 text-foreground";
  // While its computer can be reached, its answer is soon enough.
  if (one.delivery === "received") return null;
  if (one.delivery === "waiting" && !writing.held) return null;
  return (
    <p className="flex items-center gap-2 text-caption text-muted-foreground">
      {one.delivery === "waiting"
        ? words.sendWaits
        : one.delivery === "taken_back"
          ? words.takenBack
          : words.notDelivered}
      {one.delivery === "waiting" && !box && (
        <button
          type="button"
          className={act}
          onClick={() => writing.onTakeBack(one.id)}
        >
          {words.takeBack}
        </button>
      )}
      {one.delivery === "not_delivered" && gone && (
        <Keeping
          words={words}
          one={one}
          className={act}
          onDiscard={writing.onDiscard}
        />
      )}
      {one.delivery === "not_delivered" && !gone && !box && (
        <button
          type="button"
          className={act}
          onClick={() => writing.onSendAgain(one)}
        >
          {words.sendAgain}
        </button>
      )}
    </p>
  );
}

// Sent again to a chat that is gone, words would only fail once more.
function Keeping({
  words,
  one,
  className,
  onDiscard,
}: {
  words: Words;
  one: Written;
  className: string;
  onDiscard: (id: string) => void;
}) {
  const { outcome, copy } = useCopy(one.text);
  return (
    <>
      <button
        type="button"
        className={className}
        aria-label={words.copy}
        onClick={() => void copy()}
      >
        {outcome === "copied" ? <Check aria-hidden /> : words.copy}
      </button>
      <button
        type="button"
        className={className}
        onClick={() => onDiscard(one.id)}
      >
        {words.discard}
      </button>
    </>
  );
}
