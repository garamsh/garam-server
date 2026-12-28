// The first screen of an approved browser: the chats of each of the
// owner's computers. A state of one computer stands under its name. Of
// the states of the whole page one is said: a card where no chat can be
// used, else a band above them.

import { useEffect, useRef, useState, type ReactNode } from "react";

import { LoaderCircle, Monitor } from "lucide-react";

import { ChatWhose } from "@garam/design/chat/list.tsx";
import { useNow } from "@garam/design/chat/work.ts";
import { BotAvatar } from "@garam/design/components/bot-avatar";
import { UnreadDot } from "@garam/design/components/unread-dot";
import { parseBotLook } from "@garam/design/lib/bot-look";
import { Button } from "@garam/design/ui/button";

import { Card, Mark, OUTLINE } from "./card";

import { Lists, type Bot, type Chat, type Entry, type Of } from "./lists";
import { link, type Host, type Link, type Status } from "./link";
import type { Words } from "./words";

/** A break shorter than this is not spoken of. */
export const BLINK = 3000;
/** What is said of a break stays at least this long. */
export const SHOWN = 1000;

type Seen = { status: Status; hosts: Host[] };

export function Home({
  words,
  account,
  nickname,
  onSignOut,
  onGone,
  children,
}: {
  words: Words;
  account: string;
  nickname: string;
  onSignOut: () => void;
  onGone: (why: "removed" | "out") => void;
  children?: ReactNode;
}) {
  const [seen, setSeen] = useState<Seen>({ status: "connecting", hosts: [] });
  const [lists, setLists] = useState<Lists>();
  // Counts the changes of the lists, which hold them in place.
  const [, setChanges] = useState(0);

  useEffect(() => {
    let closed = false;
    let one: Link | undefined;
    const all = new Lists(
      (to, name, data) => one!.say(to, name, data),
      () => setChanges((n) => n + 1),
    );
    const visible = () => all.show(document.visibilityState === "visible");
    // What a person does here, which each computer hears once a day.
    const used = () => void one?.used();
    const uses = ["pointerdown", "keydown"];
    document.addEventListener("visibilitychange", visible);
    for (const use of uses) document.addEventListener(use, used);
    void link(account, {
      status: (status) => {
        if (status === "removed" || status === "out") return onGone(status);
        all.status(status);
        setSeen((was) => ({ ...was, status }));
      },
      hosts: (hosts) => {
        all.hosts(hosts);
        setSeen((was) => ({ ...was, hosts }));
      },
      heard: (heard) => all.heard(heard),
      // Nothing is written from this screen.
      unsent: () => {},
      clock: (wrong) => all.clock(wrong),
    }).then((made) => {
      if (closed) return;
      if (!made) return onGone("removed");
      one = made;
      setLists(all);
      visible();
      made.run().catch(() => onGone("out"));
    });
    return () => {
      closed = true;
      document.removeEventListener("visibilitychange", visible);
      for (const use of uses) document.removeEventListener(use, used);
      one?.close();
      all.close();
    };
  }, [account, onGone]);

  const broken = seen.status === "offline";
  const [lost, setLost] = useState(false);
  const since = useRef(0);
  useEffect(() => {
    if (broken === lost) return;
    const wait = broken ? BLINK : since.current + SHOWN - Date.now();
    const later = setTimeout(
      () => {
        since.current = Date.now();
        setLost(broken);
      },
      Math.max(0, wait),
    );
    return () => clearTimeout(later);
  }, [broken, lost]);

  // Read each minute, for the words that name a time or a day.
  const now = useNow(false, true);
  const who = (
    <p className="flex min-h-11 items-center justify-center gap-1 text-[14px] text-muted-foreground">
      <span>{words.account(nickname)}</span>
      <button
        type="button"
        className="min-h-11 px-2 text-foreground underline underline-offset-4"
        onClick={onSignOut}
      >
        {words.signOut}
      </button>
    </p>
  );

  const card =
    seen.status === "parted"
      ? [undefined, words.olderList]
      : seen.status === "elsewhere"
        ? [words.elsewhereTitle, words.elsewhere]
        : seen.status === "ready" && seen.hosts.length === 0
          ? [words.noHostTitle, words.noHost]
          : undefined;
  if (card) {
    const [title, text] = card;
    return (
      <main className="mx-auto flex min-h-dvh w-full flex-col items-center justify-center px-4 py-8 text-center">
        <p className="flex items-center gap-2 text-[22px] font-title">
          <Mark /> GARAM
        </p>
        <Card>
          {title && <h1 className="mb-2 text-[21px] font-title">{title}</h1>}
          <p
            role="status"
            className="whitespace-pre-line text-muted-foreground"
          >
            {text}
          </p>
        </Card>
        <div className="mt-6">{who}</div>
        {children}
      </main>
    );
  }

  const limited = seen.hosts.some(
    (host) => lists?.get(host.id)?.held === "limit",
  );
  const band =
    "flex min-h-11 items-center justify-center gap-3 border-b bg-muted px-3 text-[14px]";
  return (
    <div className="flex min-h-dvh flex-col break-keep">
      {lost ? (
        <p role="status" className={band}>
          <LoaderCircle aria-hidden className="size-4 animate-spin" />
          {words.reconnecting}
        </p>
      ) : (
        limited && (
          <div role="status" className={band}>
            {words.limit}
            <button
              type="button"
              className="min-h-11 shrink-0 font-semibold underline underline-offset-4"
              onClick={() => lists?.retry()}
            >
              {words.retry}
            </button>
          </div>
        )
      )}
      <main className="mx-auto flex w-full max-w-[640px] flex-1 flex-col px-4 py-4">
        <h1 className="px-2 py-2 text-[22px] font-title">{words.chats}</h1>
        {seen.status === "connecting" && (
          <p className="px-2 py-3 text-muted-foreground">{words.loading}</p>
        )}
        {seen.hosts.map((host) => (
          <Part
            key={host.id}
            words={words}
            host={host}
            of={lists?.get(host.id)}
            alone={seen.hosts.length === 1}
            now={now}
            onReconnect={onSignOut}
          />
        ))}
        <div className="mt-auto pt-4">{who}</div>
        {children}
      </main>
    </div>
  );
}

/** A time of day where it is today, else the day. */
export function when(at: number, now: number, words: Words): string {
  const day = (t: number) => new Date(t).toDateString();
  const lang = document.documentElement.lang || undefined;
  if (day(at) === day(now)) {
    return new Intl.DateTimeFormat(lang, {
      hour: "2-digit",
      minute: "2-digit",
      hourCycle: "h23",
    }).format(at);
  }
  // Noon, so that a day of 23 or 25 hours is still the one before.
  const noon = new Date(now).setHours(12, 0, 0, 0);
  if (day(at) === day(noon - 24 * 60 * 60 * 1000)) return words.yesterday;
  return new Intl.DateTimeFormat(lang, {
    month: "short",
    day: "numeric",
  }).format(at);
}

function Part({
  words,
  host,
  of,
  alone,
  now,
  onReconnect,
}: {
  words: Words;
  host: Host;
  of: Of | undefined;
  /** It is the only computer, which is named where it has a state. */
  alone: boolean;
  now: number;
  onReconnect: () => void;
}) {
  const since = of?.at ?? (host.since ? Date.parse(host.since) : undefined);
  const said =
    of?.held === "web_off"
      ? words.webOff
      : of?.held === "released"
        ? words.released
        : of?.skewed || of?.held === "clock"
          ? words.clockWrong
          : undefined;
  const chats = [...(of?.chats.values() ?? [])]
    .filter((chat) => !chat.archived)
    .sort((a, b) => (b.last?.at ?? 0) - (a.last?.at ?? 0));
  const waiting = [...(of?.entries.values() ?? [])].filter(
    (entry) => entry.state === "open",
  );
  return (
    <section aria-label={host.name} className="mt-4">
      {(!alone || said || !host.connected) && (
        <div className="flex items-start gap-2 px-2 text-[14px]">
          <Monitor aria-hidden className="mt-0.5 size-4 shrink-0" />
          <div className="min-w-0">
            <h2 className="flex gap-2">
              <bdi className="min-w-0 truncate font-semibold">
                {host.connected ? host.name : words.hostOff(host.name)}
              </bdi>
              {!host.connected && since !== undefined && (
                <span className="shrink-0 text-muted-foreground">
                  {words.asOf(when(since, now, words))}
                </span>
              )}
            </h2>
            {said && (
              <p role="status" className="text-muted-foreground">
                {said}
              </p>
            )}
          </div>
          {of?.held === "released" && (
            <Button
              variant="outline"
              className={`${OUTLINE} ml-auto h-11 shrink-0`}
              // Its computer never takes it back: this browser is
              // approved anew, after signing out and in again.
              onClick={onReconnect}
            >
              {words.reconnect}
            </Button>
          )}
        </div>
      )}
      {host.connected && !of?.at && !of?.held && (
        <p className="flex items-center gap-2 px-2 py-3 text-muted-foreground">
          <LoaderCircle aria-hidden className="size-4 animate-spin" />
          {words.loading}
        </p>
      )}
      <ul className="mt-1 flex flex-col">
        {chats.map((chat) => (
          <Row
            key={chat.id}
            words={words}
            chat={chat}
            bot={of?.bots.get(chat.bots?.[0] ?? "")}
            waiting={waiting.find((entry) => entry.chat === chat.id)}
            off={!host.connected || said !== undefined}
            now={now}
          />
        ))}
      </ul>
    </section>
  );
}

function Row({
  words,
  chat,
  bot,
  waiting,
  off,
  now,
}: {
  words: Words;
  chat: Chat;
  bot: Bot | undefined;
  waiting: Entry | undefined;
  off: boolean;
  now: number;
}) {
  const state = off || bot?.state === "offline" ? "offline" : bot?.state;
  const space = bot?.space;
  const line = waiting?.title ?? waiting?.text ?? chat.last?.text ?? "";
  return (
    <li className="flex min-h-16 items-center gap-3 px-2 py-2">
      <span className="relative shrink-0">
        <BotAvatar
          botId={bot?.id ?? chat.id}
          look={bot?.look ? parseBotLook(bot.look, bot.id) : undefined}
          size={44}
        />
        {state === "working" ? (
          <LoaderCircle
            aria-hidden
            className="absolute -right-0.5 -bottom-0.5 size-4 animate-spin rounded-full bg-background text-brand"
          />
        ) : (
          <span
            aria-hidden
            className={`absolute right-0 bottom-0 size-3 rounded-full border-2 border-background ${state === "offline" ? "bg-muted-foreground" : "bg-emerald-500"}`}
          />
        )}
        <span className="sr-only">
          {state === "working"
            ? words.working
            : state === "offline"
              ? words.offline
              : words.online}
        </span>
      </span>
      <span className="flex min-w-0 flex-1 flex-col">
        <span className="flex items-center gap-2">
          <bdi className="min-w-0 flex-1 truncate font-semibold">
            {chat.title}
          </bdi>
          {chat.unread > 0 && <UnreadDot label={words.unread(chat.unread)} />}
          {chat.last && (
            <span className="shrink-0 text-[13px] text-muted-foreground">
              {when(chat.last.at, now, words)}
            </span>
          )}
        </span>
        <span className="flex min-w-0 items-center gap-1.5 text-[14px] text-muted-foreground">
          {space?.kind === "organization" && space.name ? (
            <ChatWhose org={{ id: space.name, name: space.name }} line={line} />
          ) : space?.kind === "personal" ? (
            <ChatWhose you={words.you} line={line} />
          ) : (
            <span className="truncate">{line}</span>
          )}
        </span>
      </span>
    </li>
  );
}
