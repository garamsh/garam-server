// The first screen of an approved browser: the chats of each of the
// owner's computers, and beside them the one that is open. A state of one computer stands under its name. Of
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

import { Confirm } from "./confirm";
import { Kept } from "./copy";
import { Conversation, type Box } from "./conversation";
import { Lists, type Bot, type Chat, type Entry, type Of } from "./lists";
import { link, type Host, type Link, type Status } from "./link";
import { Outbox, type Written } from "./outbox";
import { Reading } from "./reading";
import { Doing, YourTurn, type Pc } from "./turn";
import { when } from "./when";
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
  // Counts the changes of the lists and of the open chat, which hold
  // them in place.
  const [, setChanges] = useState(0);
  const [picked, setPicked] = useState<{ host: string; chat: string }>();
  const [reading, setReading] = useState<Reading>();
  // What a dialog asks before this browser is signed out.
  const [asking, setAsking] = useState<"again" | "out">();
  const linked = useRef<Link>(undefined);
  const open = useRef<Reading>(undefined);
  const [outbox, setOutbox] = useState<Outbox>();
  // What is written and not sent, by computer and chat.
  const [drafts, setDrafts] = useState<Record<string, string>>({});

  useEffect(() => {
    let closed = false;
    let one: Link | undefined;
    const all = new Lists(
      (to, name, data) => one!.say(to, name, data),
      () => setChanges((n) => n + 1),
    );
    const out = new Outbox(() => setChanges((n) => n + 1));
    let listed: Host[] = [];
    // The words that waited as the page was last closed.
    const restore = () => {
      for (const { id } of listed) {
        void one?.waiting(id).then((waiting) => out.restore(id, waiting));
      }
    };
    const visible = () => {
      const on = document.visibilityState === "visible";
      all.show(on);
      open.current?.show(on);
    };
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
        listed = hosts;
        out.only(new Set(hosts.map((host) => host.id)));
        restore();
        setSeen((was) => ({ ...was, hosts }));
      },
      heard: (heard) => {
        all.heard(heard);
        out.heard(heard);
        open.current?.heard(heard);
      },
      unsent: (to, word) => out.unsent(to, word),
      clock: (wrong) => all.clock(wrong),
    }).then((made) => {
      if (closed) return;
      if (!made) return onGone("removed");
      one = made;
      linked.current = made;
      setLists(all);
      setOutbox(out);
      restore();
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

  // Back, of the browser or of the page, closes the open chat.
  useEffect(() => {
    const back = () => setPicked(undefined);
    window.addEventListener("popstate", back);
    return () => window.removeEventListener("popstate", back);
  }, []);
  const pick = (host: string, chat: string) => {
    // No address names a chat: the history holds only that one is open.
    if (!picked) history.pushState({ chat: true }, "");
    outbox?.reopened(host, chat);
    setPicked({ host, chat });
  };

  useEffect(() => {
    if (!picked) return;
    const one = new Reading(
      picked.host,
      picked.chat,
      (to, name, data, named) =>
        linked.current!.say(to, name, data, undefined, named),
      () => setChanges((n) => n + 1),
    );
    one.show(document.visibilityState === "visible");
    open.current = one;
    setReading(one);
    return () => {
      one.close();
      open.current = undefined;
      setReading(undefined);
    };
  }, [picked]);

  const at = seen.hosts.find((host) => host.id === picked?.host);
  const of = at && lists?.get(at.id);
  const served = of?.held !== "web_off" && of?.held !== "released";
  const reachable = seen.status === "ready" && !!at?.connected && served;
  useEffect(() => reading?.connect(reachable), [reading, reachable]);

  // Says words to a chat; they wait here until its computer has them.
  // Each is noted as it is named, before it goes out: its receipt can
  // arrive before the send is over.
  const write = (host: string, chat: string, text: string) =>
    new Promise<void>((kept, refused) => {
      const data = { chat, text, writtenAt: Date.now() };
      linked
        .current!.say(host, "chat.write", data, undefined, (id) => {
          outbox!.wrote(host, id, chat, text);
          kept();
        })
        .catch(refused);
    });
  const takeBack = (host: string, id: string) =>
    void linked
      .current!.say(host, "chat.take_back", { sent: id }, undefined, (said) =>
        outbox!.taking(said, id),
      )
      .catch(() => {});
  const sendAgain = (one: Written) =>
    void write(one.host, one.chat, one.text)
      .then(() => outbox!.forget(one.id))
      .catch(() => {});
  const answer = (host: string, entry: Entry, pick: string) =>
    new Promise<void>((done) => {
      const data = {
        card: entry.id,
        digest: entry.digest!,
        action: "accept",
        pick,
      };
      linked
        .current!.say(host, "card.answer", data, undefined, (id) => {
          outbox!.answered(host, id, entry.id, pick);
          done();
        })
        .catch(() => {
          outbox!.fail(host, entry.id);
          done();
        });
    });
  const takeAnswerBack = (host: string, card: string) => {
    const sent = outbox!.answer(host, card);
    if (sent) takeBack(host, sent.id);
  };
  const written = outbox?.all() ?? [];
  // All that signing out loses: what no computer has, and what is in a
  // box still.
  const unsent = [
    ...written.filter(
      (one) => one.delivery === "waiting" || one.delivery === "not_delivered",
    ),
    ...Object.entries(drafts)
      .filter(([, text]) => text.trim())
      .map(([id, text]) => ({ id, text })),
  ];
  // Those whose chat is listed no longer are kept apart (spec 10.8).
  const apart = written.filter(
    (one) =>
      one.delivery === "not_delivered" &&
      !lists?.get(one.host)?.chats.has(one.chat),
  );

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
        onClick={() => (unsent.length > 0 ? setAsking("out") : onSignOut())}
      >
        {words.signOut}
      </button>
    </p>
  );

  const dialog = asking && (
    <Confirm
      words={words}
      kind={asking}
      others={seen.hosts.length > 1}
      unsent={unsent}
      onCancel={() => setAsking(undefined)}
      onConfirm={onSignOut}
    />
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
        {dialog}
      </main>
    );
  }

  const pcs: Pc[] = seen.hosts.flatMap((host) => {
    const of = lists?.get(host.id);
    return of ? [{ host, of }] : [];
  });
  const others = seen.hosts.length > 1;
  const limited = seen.hosts.some(
    (host) => lists?.get(host.id)?.held === "limit",
  );
  const band =
    "flex min-h-11 items-center justify-center gap-3 border-b bg-muted px-3 text-[14px]";
  return (
    <div className="flex h-dvh flex-col break-keep">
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
              onClick={() => {
                lists?.retry();
                reading?.retry();
              }}
            >
              {words.retry}
            </button>
          </div>
        )
      )}
      <div className="flex min-h-0 flex-1">
        <main
          className={
            picked
              ? "flex w-80 shrink-0 flex-col overflow-y-auto border-r px-4 py-4 max-md:hidden"
              : "mx-auto flex w-full max-w-[640px] flex-col overflow-y-auto px-4 py-4"
          }
        >
          <h1 className="px-2 py-2 text-[22px] font-title">{words.chats}</h1>
          {seen.status === "connecting" && (
            <p className="px-2 py-3 text-muted-foreground">{words.loading}</p>
          )}
          <YourTurn
            words={words}
            pcs={pcs}
            now={now}
            answering={{
              outbox,
              lost,
              onAnswer: answer,
              onTakeBack: takeAnswerBack,
            }}
            onOpen={pick}
            off={(host, of) =>
              [words.hostOff(host.name), asOf(words, host, of, now)]
                .filter(Boolean)
                .join(", ")
            }
          />
          <Doing words={words} pcs={pcs} onOpen={pick} />
          {seen.hosts.map((host) => (
            <Part
              key={host.id}
              words={words}
              host={host}
              of={lists?.get(host.id)}
              alone={!others}
              now={now}
              open={picked?.host === host.id ? picked.chat : undefined}
              onOpen={(chat) => pick(host.id, chat)}
              onReconnect={() => setAsking("again")}
            />
          ))}
          {apart.length > 0 && (
            <section aria-label={words.apart} className="mt-4 px-2 text-[14px]">
              <h2 className="font-semibold">{words.apart}</h2>
              <ul className="mt-2 flex flex-col gap-2">
                {apart.map((one) => (
                  <Kept
                    key={one.id}
                    words={words}
                    text={one.text}
                    onDiscard={() => outbox!.forget(one.id)}
                  />
                ))}
              </ul>
            </section>
          )}
          <div className="mt-auto pt-4">{who}</div>
          {children}
        </main>
        {picked && (
          <Conversation
            key={`${picked.host} ${picked.chat}`}
            words={words}
            reading={reading}
            chat={of?.chats.get(picked.chat)}
            bots={of?.bots}
            state={at && headState(words, at, of, now)}
            box={at && boxOf(words, at, of, others, () => setAsking("again"))}
            writing={{
              held: !at?.connected || lost,
              written: outbox?.of(picked.host, picked.chat) ?? [],
              draft: drafts[`${picked.host} ${picked.chat}`] ?? "",
              onDraft: (text) =>
                setDrafts((was) => ({
                  ...was,
                  [`${picked.host} ${picked.chat}`]: text,
                })),
              onSend: (text) => write(picked.host, picked.chat, text),
              onTakeBack: (id) => takeBack(picked.host, id),
              onDiscard: (id) => outbox!.forget(id),
              onSendAgain: sendAgain,
            }}
            now={now}
            onBack={() => history.back()}
          />
        )}
      </div>
      {dialog}
    </div>
  );
}

/** The word for a state of one computer. */
function saidOf(words: Words, of: Of | undefined): string | undefined {
  return of?.held === "web_off"
    ? words.webOff
    : of?.held === "released"
      ? words.released
      : of?.skewed || of?.held === "clock"
        ? words.clockWrong
        : undefined;
}

/** When what is shown of a computer that is off was said. */
function asOf(
  words: Words,
  host: Host,
  of: Of | undefined,
  now: number,
): string | undefined {
  const since = of?.at ?? (host.since ? Date.parse(host.since) : undefined);
  if (host.connected || since === undefined) return;
  return words.asOf(when(since, now, words));
}

function headState(
  words: Words,
  host: Host,
  of: Of | undefined,
  now: number,
): string | undefined {
  const said = saidOf(words, of);
  if (said) return `${host.name}, ${said}`;
  if (host.connected) return;
  return [words.hostOff(host.name), asOf(words, host, of, now)]
    .filter(Boolean)
    .join(", ");
}

function boxOf(
  words: Words,
  host: Host,
  of: Of | undefined,
  others: boolean,
  reconnect: () => void,
): Box | undefined {
  if (of?.held === "web_off") {
    return { title: words.webOffTitle(host.name), text: words.webOffText };
  }
  if (of?.held === "released") {
    const more = others ? ` ${words.releasedOthers}` : "";
    return {
      title: words.releasedTitle(host.name),
      text: words.releasedText + more,
      reconnect,
    };
  }
  if (of?.skewed || of?.held === "clock") {
    return { title: words.clockTitle(host.name), text: words.clockText };
  }
  return;
}

function Part({
  words,
  host,
  of,
  alone,
  now,
  open,
  onOpen,
  onReconnect,
}: {
  words: Words;
  host: Host;
  of: Of | undefined;
  /** It is the only computer, which is named where it has a state. */
  alone: boolean;
  now: number;
  /** The chat of this computer that is open. */
  open: string | undefined;
  onOpen: (chat: string) => void;
  onReconnect: () => void;
}) {
  const said = saidOf(words, of);
  const since = asOf(words, host, of, now);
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
              {since && (
                <span className="shrink-0 text-muted-foreground">{since}</span>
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
            current={chat.id === open}
            onOpen={() => onOpen(chat.id)}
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
  current,
  onOpen,
}: {
  words: Words;
  chat: Chat;
  bot: Bot | undefined;
  waiting: Entry | undefined;
  off: boolean;
  now: number;
  current: boolean;
  onOpen: () => void;
}) {
  const state = off || bot?.state === "offline" ? "offline" : bot?.state;
  const space = bot?.space;
  const line = waiting?.title ?? waiting?.text ?? chat.last?.text ?? "";
  return (
    <li>
      <button
        type="button"
        aria-current={current || undefined}
        className="flex min-h-16 w-full items-center gap-3 rounded-lg px-2 py-2 text-left aria-current:bg-muted"
        onClick={onOpen}
      >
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
              <ChatWhose
                org={{ id: space.name, name: space.name }}
                line={line}
              />
            ) : space?.kind === "personal" ? (
              <ChatWhose you={words.you} line={line} />
            ) : (
              <span className="truncate">{line}</span>
            )}
          </span>
        </span>
      </button>
    </li>
  );
}
