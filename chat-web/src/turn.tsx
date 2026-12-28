// What waits for the owner and the works in hand, above the chats: the
// phone's home (garam-mobile/lib/home) in the web chat's parts.

import { useState, type ReactNode } from "react";

import { useNow } from "@garam/design/chat/work.ts";
import { ChoosePart } from "@garam/design/chat/card/choose.tsx";
import { ContactPart } from "@garam/design/chat/card/contact.tsx";
import type { Card, CardPort } from "@garam/design/chat/card/port.ts";
import { BotAvatar } from "@garam/design/components/bot-avatar";
import { parseBotLook } from "@garam/design/lib/bot-look";
import { Button } from "@garam/design/ui/button";

import { OUTLINE } from "./card";
import type { Bot, Entry, Of, Work } from "./lists";
import type { Host } from "./link";
import type { Outbox } from "./outbox";
import { when } from "./when";
import type { Words } from "./words";

/** One computer and what is had of it. */
export type Pc = { host: Host; of: Of };

export type Answering = {
  outbox: Outbox | undefined;
  onAnswer: (host: string, entry: Entry, pick: string) => Promise<void>;
  onTakeBack: (host: string, card: string) => void;
  /** garam cannot be reached now. */
  lost: boolean;
};

// A state in which a computer takes no answer from here.
const barred = (of: Of) => of.held === "released" || of.held === "clock";

const inHand = (work: Work) =>
  work.state === "running" || work.state === "waiting";

const waits = (entry: Entry) => entry.state !== "withdrawn";

export function YourTurn({
  words,
  pcs,
  now,
  answering,
  onOpen,
  off,
}: {
  words: Words;
  pcs: Pc[];
  now: number;
  answering: Answering;
  onOpen: (host: string, chat: string) => void;
  /** What is said of a computer that is off, above its cards. */
  off: (host: Host, of: Of) => string;
}) {
  // Those of computers that are on stand first.
  const shown = [...pcs]
    .sort((a, b) => Number(b.host.connected) - Number(a.host.connected))
    .filter(({ of }) => [...of.entries.values()].some(waits));
  if (shown.length === 0) return null;
  return (
    <section aria-label={words.yourTurn} className="mt-4">
      <h2 className="px-2 font-semibold">{words.yourTurn}</h2>
      {shown.map(({ host, of }) => (
        <div key={host.id}>
          {!host.connected && (
            <p className="mt-2 px-2 text-[14px] text-muted-foreground">
              <bdi>{off(host, of)}</bdi>
            </p>
          )}
          <ul className="flex flex-col">
            {[...of.entries.values()].filter(waits).map((entry) => {
              const chat =
                entry.chat && of.chats.has(entry.chat) ? entry.chat : undefined;
              const open = chat ? () => onOpen(host.id, chat) : undefined;
              const bot = of.bots.get(entry.bot);
              return (
                <li key={entry.id} className="px-2 py-2">
                  <Heading
                    words={words}
                    bot={bot}
                    id={entry.bot}
                    at={entry.at}
                    now={now}
                    onOpen={open}
                  />
                  {["send", "task", "comment", "meeting"].includes(
                    entry.kind,
                  ) ? (
                    <>
                      <Text
                        title={
                          entry.title ??
                          (entry.kind === "send"
                            ? words.sendQuestion
                            : entry.text)
                        }
                      />
                      {entry.kind === "send" && <Muted>{words.sendOnPc}</Muted>}
                    </>
                  ) : (
                    <Question
                      words={words}
                      host={host}
                      of={of}
                      entry={entry}
                      answering={answering}
                    />
                  )}
                </li>
              );
            })}
          </ul>
        </div>
      ))}
    </section>
  );
}

function Heading({
  words,
  bot,
  id,
  at,
  now,
  onOpen,
}: {
  words: Words;
  bot: Bot | undefined;
  id: string;
  at: number;
  now: number;
  onOpen: (() => void) | undefined;
}) {
  const inside = (
    <>
      <BotAvatar
        botId={id}
        look={bot?.look ? parseBotLook(bot.look, bot.id) : undefined}
        size={28}
      />
      <bdi className="min-w-0 truncate font-semibold">{bot?.name}</bdi>
      <span className="ml-auto shrink-0 text-[13px] text-muted-foreground">
        {when(at, now, words)}
      </span>
    </>
  );
  const row = "flex min-h-11 w-full items-center gap-2 text-left text-[14px]";
  return onOpen ? (
    <button type="button" className={row} onClick={onOpen}>
      {inside}
    </button>
  ) : (
    <div className={row}>{inside}</div>
  );
}

function Text({ title }: { title: string }) {
  return (
    <p dir="auto" className="whitespace-pre-wrap wrap-anywhere">
      {title}
    </p>
  );
}

function Muted({ children }: { children: ReactNode }) {
  return (
    <p className="text-[14px] wrap-anywhere text-muted-foreground">
      {children}
    </p>
  );
}

// A bot's card with its buttons, or what became of the answer.
function Question({
  words,
  host,
  of,
  entry,
  answering,
}: {
  words: Words;
  host: Host;
  of: Of;
  entry: Entry;
  answering: Answering;
}) {
  const [busy, setBusy] = useState(false);
  const buttons = entry.buttons ?? [];
  const label = (pick: string) =>
    buttons.find((b) => b.const === pick)?.title ?? pick;
  const contact = entry.kind === "contact";
  const facts = [
    // A contact's card says each one's beside its name.
    ...(contact ? [] : (entry.facts ?? [])).map((fact) =>
      [fact.of && label(fact.of), `${fact.name}: ${fact.value}`]
        .filter(Boolean)
        .join(" · "),
    ),
  ];
  const sent = answering.outbox?.answer(host.id, entry.id);

  const foot = () => {
    if (entry.answer) {
      const { pick, words: own, device } = entry.answer;
      return (
        <Stands
          said={own ?? (pick === undefined ? "" : label(pick))}
          state={device ? words.answeredOn(device) : words.answeredElsewhere}
        />
      );
    }
    if (sent) {
      const held = !host.connected || answering.lost;
      return (
        <>
          <Stands
            said={label(sent.pick)}
            state={held ? words.held : words.answerSending}
          />
          {held && (
            <Button
              variant="outline"
              className={`${OUTLINE} mt-2 h-11`}
              onClick={() => answering.onTakeBack(host.id, entry.id)}
            >
              {words.takeBackAnswer}
            </Button>
          )}
        </>
      );
    }
    const answerable =
      entry.here &&
      (contact || entry.kind === "choose") &&
      entry.digest !== undefined &&
      buttons.length > 0 &&
      !barred(of);
    if (!answerable) return <Stands said={words.answerOnPc} />;
    const card: Card = {
      id: entry.id,
      kind: entry.kind,
      message: entry.text,
      choices: buttons.map((b) => ({ ...b, title: b.title ?? b.const })),
      facts: entry.facts ?? [],
      revision: entry.digest!,
      state: entry.state,
    };
    const Part = contact ? ContactPart : ChoosePart;
    return (
      <div className="mt-2">
        <Part
          card={card}
          // These parts ask an app for nothing but words.
          port={{ say: () => words.choose } as unknown as CardPort}
          busy={busy}
          press={({ pick }) => {
            setBusy(true);
            void answering
              .onAnswer(host.id, entry, pick!)
              .finally(() => setBusy(false));
          }}
        />
      </div>
    );
  };

  return (
    <>
      <Text title={entry.title ?? entry.text} />
      {entry.title !== undefined && <Muted>{entry.text}</Muted>}
      {facts.map((fact) => (
        <Muted key={fact}>{fact}</Muted>
      ))}
      {foot()}
      {answering.outbox?.didFail(host.id, entry.id) && !entry.answer && (
        <p role="alert" className="mt-1 text-[14px] text-destructive">
          {words.answerFailed}
        </p>
      )}
    </>
  );
}

function Stands({ said, state }: { said: string; state?: string }) {
  return (
    <p
      role="status"
      className="mt-2 flex min-h-11 flex-wrap items-center justify-between gap-2 rounded-[10px] bg-muted px-3 text-[14px]"
    >
      <bdi className="min-w-0 wrap-anywhere">{said}</bdi>
      {state && <span className="text-muted-foreground">{state}</span>}
    </p>
  );
}

export function Doing({
  words,
  pcs,
  onOpen,
}: {
  words: Words;
  pcs: Pc[];
  onOpen: (host: string, chat: string) => void;
}) {
  const works = pcs.flatMap(({ host, of }) =>
    host.connected
      ? [...of.works.values()].filter(inHand).map((work) => ({
          host: host.id,
          of,
          work,
        }))
      : [],
  );
  // Said beside the works of others: alone, its own state says it.
  const off = pcs.filter(({ host }) => !host.connected);
  // Each second, for how long a work has run.
  const now = useNow(works.length > 0);
  if (works.length === 0) return null;
  return (
    <section aria-label={words.doing} className="mt-4">
      <h2 className="px-2 font-semibold">{words.doing}</h2>
      <ul>
        {works.map(({ host, of, work }) => {
          const bot = of.bots.get(work.bot);
          const chat =
            work.chat && of.chats.has(work.chat) ? work.chat : undefined;
          return (
            <li key={`${host} ${work.id}`}>
              <button
                type="button"
                disabled={!chat}
                className="flex min-h-14 w-full items-center gap-3 px-2 py-1 text-left"
                onClick={() => onOpen(host, chat!)}
              >
                <BotAvatar
                  botId={work.bot}
                  look={bot?.look ? parseBotLook(bot.look, bot.id) : undefined}
                  size={32}
                />
                <span className="flex min-w-0 flex-1 flex-col">
                  <span className="flex gap-2">
                    <bdi className="min-w-0 flex-1 truncate">
                      {work.name ?? words.botWorking}
                    </bdi>
                    <span className="shrink-0 text-[13px] text-muted-foreground">
                      {work.startedAt !== undefined &&
                        elapsed(now - work.startedAt, words)}
                    </span>
                  </span>
                  <span className="truncate text-[14px] text-muted-foreground">
                    <bdi>{bot?.name}</bdi>
                    {work.total !== undefined &&
                      work.total > 0 &&
                      work.done !== undefined &&
                      ` · ${words.partsDone(work.total, work.done)}`}
                  </span>
                </span>
              </button>
            </li>
          );
        })}
      </ul>
      {off.map(({ host }) => (
        <p
          key={host.id}
          className="px-2 py-1 text-[14px] text-muted-foreground"
        >
          <bdi>{words.workUnknown(host.name)}</bdi>
        </p>
      ))}
    </section>
  );
}

function elapsed(ms: number, words: Words): string {
  const seconds = Math.max(0, Math.floor(ms / 1000));
  if (seconds < 60) return words.seconds(seconds);
  if (seconds < 3600) return words.minutes(Math.floor(seconds / 60));
  return words.hours(Math.floor(seconds / 3600));
}
