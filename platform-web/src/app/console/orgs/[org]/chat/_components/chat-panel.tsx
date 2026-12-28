"use client";

import Link from "next/link";
import { useCallback, useEffect, useRef, useState } from "react";

import { BotAvatar } from "@garam/design/components/bot-avatar";
import { lookOfAnswer } from "@garam/design/lib/bot-look";
import { useHeldLook } from "@/hooks/use-held-look";
import { Markdown } from "@garam/design/components/markdown";
import { readCoworkPage } from "@/features/orgs/actions";
import { useTimeZone } from "@/hooks/use-time-zone";
import { clockOf, dayName, dayOf } from "@/lib/chat-time";
import { useLocale, useTranslator } from "@/lib/messages/locale-context";
import { madeIn, type Made, type Said } from "@garam/design/chat/made.ts";
import {
  ChatOverview,
  PanelBack,
  PanelFrame,
  PanelHead,
  PanelPage,
} from "@garam/design/chat/panel.tsx";
import { Button } from "@garam/design/ui/button";

import type { ReadAt } from "../../../../_components/chat-rows";
import { orgHref } from "../../../../_components/navigation";
import { usePanelKeys } from "../../../../_components/panel-keys";
import { RowsLoading } from "../../../../_components/tasks/rows-loading";
import { earlierMessages } from "./earlier-messages";

/** What the panel shows: the chat's overview, or a page the bot made. */
export type PanelView = { view: "chat" } | { view: "page"; id: string };

type Page = { id: string; name: string; at: string };

/**
 * The panel beside a chat with a bot (garam ADR-0422): what the bot made
 * in it, a page of which opens in the same place, and the way to the
 * bot's settings.
 */
export function ChatPanel({
  org,
  grn,
  name,
  view,
  show,
  close,
  said,
  read,
  openSettings,
}: {
  org: string;
  /** The chat's bot. */
  grn: string;
  /** What the chat's bot is called. */
  name: string;
  view: PanelView;
  show: (view: PanelView) => void;
  close: () => void;
  /** The chat's messages the page holds, oldest first. */
  said: readonly Said[];
  read: ReadAt;
  /** Opens the bot's settings in the panel; none where it is unknown. */
  openSettings?: () => void;
}) {
  const t = useTranslator();
  const locale = useLocale();
  const timeZone = useTimeZone(read.timeZone);
  const keys = usePanelKeys(close, view.view === "page" ? view.id : "");
  const earlier = useEarlier(org, grn, said);
  const made = useMadeByBot(org, grn, madeIn(earlier.said, grn));
  // The page the address names, once the list it stands in holds it.
  const linked =
    view.view === "page"
      ? made.find((one) => one.kind === "page" && one.id === view.id)
      : undefined;
  const time = (at: string) =>
    dayOf(at, timeZone) === dayOf(read.now, timeZone)
      ? clockOf(at, timeZone)
      : dayName(at, { now: read.now, timeZone, locale, t });
  return (
    <PanelFrame
      ref={keys}
      tabIndex={-1}
      aria-label={t("chatPanel.title")}
      resizeLabel={t("chatPanel.resize")}
    >
      {linked?.kind === "page" ? (
        <PanelBack.Provider
          value={{
            label: t("chatPanel.back"),
            back: () => show({ view: "chat" }),
          }}
        >
          <MadePage
            key={linked.id}
            org={org}
            grn={grn}
            name={name}
            page={linked}
            close={close}
            time={time(linked.at)}
          />
        </PanelBack.Provider>
      ) : (
        <>
          <PanelHead
            title={t("chatPanel.title")}
            close={close}
            closeLabel={t("chatPanel.close")}
          />
          {earlier.failed && (
            <p role="alert" className="px-5 pt-3 text-xs text-danger">
              {t("chatPanel.earlierFailed")}
            </p>
          )}
          <ChatOverview
            labels={{
              made: t("chatPanel.made"),
              bot: t("chatPanel.bot"),
              settings: t("chatPanel.settings", { name }),
            }}
            made={made}
            time={time}
            openPage={(page) => show({ view: "page", id: page.id })}
            older={
              earlier.more && {
                label: t(
                  earlier.failed ? "chatPanel.again" : "chatPanel.earlier",
                ),
                busy: earlier.busy,
                load: earlier.more,
              }
            }
            bot={
              openSettings && {
                face: <ChosenBot grn={grn} size={28} />,
                open: openSettings,
              }
            }
          />
        </>
      )}
    </PanelFrame>
  );
}

// Every message of the chat seen while the panel stands, so that none is
// lost as the latest page moves on, with the way to read earlier ones
// where there are more.
function useEarlier(org: string, grn: string, said: readonly Said[]) {
  const [seen, setSeen] = useState<ReadonlyMap<string, Said>>(new Map());
  const [next, setNext] = useState("");
  const [busy, setBusy] = useState(false);
  // The token of the read that failed.
  const [failed, setFailed] = useState<string>();
  const all = new Map(seen);
  for (const one of said) all.set(one.id, one);
  if (all.size !== seen.size) setSeen(all);
  const load = useCallback(
    (token: string) => {
      setBusy(true);
      setFailed(undefined);
      earlierMessages(org, grn, token)
        .then(
          (page) => {
            if (page.status !== "ok") return setFailed(token);
            setSeen((now) => {
              const more = new Map(now);
              for (const one of page.said) more.set(one.id, one);
              return more;
            });
            setNext(page.next);
          },
          () => setFailed(token),
        )
        .finally(() => setBusy(false));
    },
    [org, grn],
  );
  // The latest page is read once for where the earlier ones start.
  const asked = useRef(false);
  useEffect(() => {
    if (asked.current) return;
    asked.current = true;
    load("");
  }, [load]);
  return {
    said: [...all.values()].sort(
      (a, b) => Date.parse(a.sentAt) - Date.parse(b.sentAt),
    ),
    more:
      (failed ?? (next || undefined)) === undefined
        ? undefined
        : () => load(failed ?? next),
    busy,
    failed: failed !== undefined,
  };
}

// What of `made` the bot made itself: a page it only links is another's.
function useMadeByBot(org: string, grn: string, made: readonly Made[]) {
  const [own, setOwn] = useState<ReadonlyMap<string, boolean>>(new Map());
  const asked = useRef(new Set<string>());
  const unread = made
    .flatMap((one) => (one.kind === "page" && !own.has(one.id) ? [one.id] : []))
    .join(" ");
  useEffect(() => {
    for (const id of unread.split(" ")) {
      if (!id || asked.current.has(id)) continue;
      asked.current.add(id);
      // Asked again when the list next changes.
      const again = () => void asked.current.delete(id);
      readCoworkPage(org, id).then((answer) => {
        if (!answer.ok) return again();
        setOwn((now) => new Map(now).set(id, answer.value.author === grn));
      }, again);
    }
  }, [org, grn, unread]);
  return made.filter((one) => one.kind === "page" && own.get(one.id));
}

type Read = Awaited<ReturnType<typeof readCoworkPage>>;

function MadePage({
  org,
  grn,
  name,
  page,
  time,
  close,
}: {
  org: string;
  /** The bot that made it. */
  grn: string;
  name: string;
  page: Page;
  /** When it was linked, as the panel says a time. */
  time: string;
  close: () => void;
}) {
  const t = useTranslator();
  // Null where the server never answered.
  const [read, setRead] = useState<Read | null>();
  useEffect(() => {
    let current = true;
    readCoworkPage(org, page.id).then(
      (answer) => current && setRead(answer),
      () => current && setRead(null),
    );
    return () => {
      current = false;
    };
  }, [org, page.id]);
  const found = read?.ok ? read.value : undefined;
  const failure =
    read === null
      ? t("chatPanel.unreachable")
      : read?.ok === false
        ? read.message
        : undefined;
  return (
    <PanelPage
      title={found?.title || page.name}
      face={<ChosenBot grn={grn} size={16} />}
      author={name}
      time={<time dateTime={page.at}>{time}</time>}
      close={close}
      closeLabel={t("chatPanel.close")}
      action={
        <Button asChild variant="outline" size="sm">
          <Link href={orgHref(org, `cowork/${encodeURIComponent(page.id)}`)}>
            {t("chatPanel.openInCowork")}
          </Link>
        </Button>
      }
    >
      {failure !== undefined ? (
        <p role="alert" className="text-sm text-danger">
          {t("chatPanel.readFailed", { reason: failure })}
        </p>
      ) : !found ? (
        <RowsLoading />
      ) : found.kind !== "page" ? (
        <p className="text-muted-foreground">{t("chatPanel.elsewhere")}</p>
      ) : found.body ? (
        <Markdown copyLabel={t("shared.copyCode")} text={found.body} page />
      ) : (
        <p className="text-muted-foreground">{t("chatPanel.empty")}</p>
      )}
    </PanelPage>
  );
}

// The bot's face, with the look chosen for it where one was read.
function ChosenBot({ grn, size }: { grn: string; size: 16 | 28 }) {
  const look = useHeldLook(grn);
  return (
    <BotAvatar botId={grn} look={look && lookOfAnswer(look, grn)} size={size} />
  );
}
