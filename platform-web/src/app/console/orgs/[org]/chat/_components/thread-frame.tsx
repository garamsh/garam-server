"use client";

import { ChevronLeft } from "lucide-react";
import { Suspense, use, useRef, useState } from "react";

import { useTranslator } from "@/lib/messages/locale-context";
import {
  CHAT_FACE,
  chatFace,
  chatFoot,
  chatHead,
} from "@garam/design/chat/shape.ts";
import type { Made } from "@garam/design/chat/made.ts";
import { PanelBack, PanelToggle } from "@garam/design/chat/panel.tsx";
import { Button } from "@garam/design/ui/button";

import {
  BotProfilePanel,
  placeText,
  useBotProfile,
  type BotProfile,
} from "../../../../_components/bot-profile";
import {
  ChatFace,
  ChatWhose,
  type ReadAt,
} from "../../../../_components/chat-rows";
import { IntentLink } from "../../../../_components/intent-link";
import { orgHref } from "../../../../_components/navigation";
import type { ShellChat } from "../../../../_components/org-shell";
import { useStatuses } from "../../../../_components/use-statuses";
import { ChatPanel, type PanelView } from "./chat-panel";

/**
 * The open conversation: one line on who it is with, what was said, which
 * alone scrolls, and at the bottom where to write or why one cannot.
 * Where the other end is a bot, its name is a button that opens the
 * bot's profile beside the conversation and closes it again (garam
 * ADR-0365); the panel is the one Bots opens. A chat with a bot has a
 * button that opens the panel on what was made there (garam ADR-0422).
 */
export function ThreadFrame({
  org,
  grn,
  name,
  later,
  caption,
  profile,
  whose,
  made,
  read,
  foot,
  children,
}: {
  org: string;
  grn: string;
  name: string;
  /**
   * What the list calls the chat where that is still being read; the
   * title says `name` until then, and where it answers null.
   */
  later?: Promise<string | null>;
  /** What the line under the name says where it is no bot's state. */
  caption: string | null;
  /** The bot's profile; none where the other end is not a bot. */
  profile: BotProfile | null;
  /** The chat as the list has it, with its organization and teams. */
  whose?: Pick<ShellChat, "org" | "orgName" | "teams" | "moreTeams">;
  /** What the chat's bot made in it; none where the other end is none. */
  made?: readonly Made[];
  /** What the panel's times are read against. */
  read: ReadAt;
  /** What stands under the messages; none where they were not read. */
  foot?: React.ReactNode;
  children: React.ReactNode;
}) {
  const t = useTranslator();
  const panel = useBotProfile();
  const shown = profile !== null && panel.grn === profile.grn;
  const statusOf = useStatuses([org]);
  const [view, setView] = useState<PanelView>();
  const toggle = useRef<HTMLButtonElement>(null);
  const closeAll = () => {
    setView(undefined);
    if (shown) panel.close();
    else toggle.current?.focus();
  };
  const title = later ? (
    <Suspense fallback={name}>
      <LaterName later={later} name={name} />
    </Suspense>
  ) : (
    name
  );
  return (
    <div className="relative flex min-h-0 flex-1">
      <div className="flex min-w-0 flex-1 flex-col">
        <header className={chatHead}>
          <Button
            asChild
            variant="ghost"
            size="icon"
            className="-mr-2.5 size-11 md:hidden"
          >
            <IntentLink href={orgHref(org, "chat")} aria-label={t("chat.back")}>
              <ChevronLeft className="size-5" />
            </IntentLink>
          </Button>
          <span className={chatFace}>
            <ChatFace
              grn={grn}
              name={name}
              size={CHAT_FACE}
              status={statusOf(org, grn)}
            />
          </span>
          <div
            // Its padding is taken back, so the name starts where the
            // gap ends and what is hovered stands around it.
            className="relative -mx-2 flex min-w-0 flex-col gap-0.5 rounded-md px-2 has-[button:hover]:bg-accent max-md:min-h-11 max-md:justify-center"
          >
            <h1 className="flex min-w-0 text-name font-semibold">
              {profile ? (
                <button
                  type="button"
                  data-bot-opener={profile.grn}
                  aria-expanded={shown}
                  onClick={(event) =>
                    shown
                      ? panel.close()
                      : panel.open(profile.grn, event.currentTarget)
                  }
                  // The whole block opens it, the state's line included.
                  className="flex min-w-0 outline-none after:absolute after:inset-0 after:rounded-md focus-visible:after:ring-3 focus-visible:after:ring-ring/50"
                >
                  <span className="truncate">{title}</span>
                </button>
              ) : (
                <span className="truncate">{title}</span>
              )}
            </h1>
            {whose ? (
              <ChatWhose chat={whose} />
            ) : profile ? (
              <p className="flex min-w-0 items-center gap-1 text-xs text-muted-foreground">
                <span className="truncate">
                  {placeText(profile.place, profile.placeName, t)}
                </span>
              </p>
            ) : (
              caption && (
                <p className="text-xs text-muted-foreground">{caption}</p>
              )
            )}
          </div>
          {made && (
            <PanelToggle
              ref={toggle}
              className="ml-auto"
              label={t("chatPanel.title")}
              open={shown || view !== undefined}
              onClick={() =>
                shown || view ? closeAll() : setView({ view: "chat" })
              }
            />
          )}
        </header>
        {children}
        {foot && <div className={chatFoot}>{foot}</div>}
      </div>
      {shown ? (
        // Opened from the panel, the settings have a way back to it.
        <PanelBack.Provider
          value={
            view && { label: t("chatPanel.back"), back: () => panel.close() }
          }
        >
          <BotProfilePanel
            key={profile.grn}
            profile={profile}
            onClose={closeAll}
            beside
          />
        </PanelBack.Provider>
      ) : (
        view &&
        made && (
          <ChatPanel
            org={org}
            name={name}
            view={view}
            show={setView}
            close={closeAll}
            made={made}
            read={read}
            openSettings={
              profile
                ? () => {
                    if (toggle.current) {
                      panel.open(profile.grn, toggle.current);
                    }
                  }
                : undefined
            }
          />
        )
      )}
    </div>
  );
}

function LaterName({
  later,
  name,
}: {
  later: Promise<string | null>;
  name: string;
}) {
  return use(later) ?? name;
}
