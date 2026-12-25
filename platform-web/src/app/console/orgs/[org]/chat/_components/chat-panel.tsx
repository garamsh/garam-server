"use client";

import Link from "next/link";
import { useEffect, useState, type ReactNode } from "react";

import { BotLookAvatar } from "@/components/bot-look-avatar";
import { Markdown } from "@/components/markdown";
import { readCoworkPage } from "@/features/orgs/actions";
import { useTimeZone } from "@/hooks/use-time-zone";
import { clockOf, dayName, dayOf } from "@/lib/chat-time";
import { useLocale, useTranslator } from "@/lib/messages/locale-context";
import type { Made } from "@garam/design/chat/made.ts";
import {
  ChatOverview,
  PanelBack,
  PanelFrame,
  PanelHead,
} from "@garam/design/chat/panel.tsx";
import { Button } from "@garam/design/ui/button";

import type { ReadAt } from "../../../../_components/chat-rows";
import { orgHref } from "../../../../_components/navigation";
import { usePanelKeys } from "../../../../_components/panel-keys";

/** What the panel shows: the chat's overview, or a page the bot made. */
export type PanelView =
  { view: "chat" } | { view: "page"; id: string; name: string; at: string };

type Page = Extract<PanelView, { view: "page" }>;

/**
 * The panel beside a chat with a bot (garam ADR-0422): what the bot made
 * in it, a page of which opens in the same place, and the way to the
 * bot's settings.
 */
export function ChatPanel({
  org,
  name,
  view,
  show,
  close,
  made,
  read,
  openSettings,
}: {
  org: string;
  /** What the chat's bot is called. */
  name: string;
  view: PanelView;
  show: (view: PanelView) => void;
  close: () => void;
  made: readonly Made[];
  read: ReadAt;
  /** Opens the bot's settings in the panel; none where it is unknown. */
  openSettings?: () => void;
}) {
  const t = useTranslator();
  const locale = useLocale();
  const timeZone = useTimeZone(read.timeZone);
  const keys = usePanelKeys(close);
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
      {view.view === "page" ? (
        <PanelBack.Provider
          value={{
            label: t("chatPanel.back"),
            back: () => show({ view: "chat" }),
          }}
        >
          <MadePage
            key={view.id}
            org={org}
            page={view}
            close={close}
            by={
              <>
                <BotLookAvatar name={name} size={20} />
                {name}
                <time dateTime={view.at}>{time(view.at)}</time>
              </>
            }
          />
        </PanelBack.Provider>
      ) : (
        <>
          <PanelHead
            title={t("chatPanel.title")}
            close={close}
            closeLabel={t("chatPanel.close")}
          />
          <ChatOverview
            labels={{
              made: t("chatPanel.made"),
              bot: t("chatPanel.bot"),
              settings: t("chatPanel.settings", { name }),
            }}
            made={made}
            time={time}
            openPage={(page) => {
              const found = made.find(
                (one) => one.kind === "page" && one.id === page.id,
              );
              if (found) {
                show({
                  view: "page",
                  id: page.id,
                  name: page.name,
                  at: found.at,
                });
              }
            }}
            bot={
              openSettings && {
                face: <BotLookAvatar name={name} size={28} />,
                open: openSettings,
              }
            }
          />
        </>
      )}
    </PanelFrame>
  );
}

type Read = Awaited<ReturnType<typeof readCoworkPage>>;

function MadePage({
  org,
  page,
  by,
  close,
}: {
  org: string;
  page: Page;
  /** Who made it and when. */
  by: ReactNode;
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
  const title = found?.title || page.name;
  return (
    <>
      <PanelHead
        title={title}
        close={close}
        closeLabel={t("chatPanel.close")}
        action={
          <Button asChild variant="outline" size="sm">
            <Link href={orgHref(org, `cowork/${encodeURIComponent(page.id)}`)}>
              {t("chatPanel.openInCowork")}
            </Link>
          </Button>
        }
      />
      <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto p-7 text-[0.9375rem] leading-7 max-md:px-5 max-md:py-6 max-md:text-base">
        <h1 className="text-2xl font-semibold break-words">{title}</h1>
        <p className="flex items-center gap-2 text-sm text-muted-foreground">
          {by}
        </p>
        {failure !== undefined && (
          <p role="alert" className="text-sm text-danger">
            {t("chatPanel.readFailed", { reason: failure })}
          </p>
        )}
        {found?.kind === "page" && found.body && <Markdown text={found.body} />}
      </div>
    </>
  );
}
