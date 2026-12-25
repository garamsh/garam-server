"use client";

import { ArrowLeft, ChevronRight } from "lucide-react";
import { Suspense, use } from "react";

import { useTranslator } from "@/lib/messages/locale-context";
import { Button } from "@garam/design/ui/button";

import {
  BotProfilePanel,
  placeText,
  useBotProfile,
  type BotProfile,
} from "../../../../_components/bot-profile";
import { ChatFace, ChatWhose } from "../../../../_components/chat-rows";
import { IntentLink } from "../../../../_components/intent-link";
import { orgHref } from "../../../../_components/navigation";
import type { ShellChat } from "../../../../_components/org-shell";
import { useStatuses } from "../../../../_components/use-statuses";

/**
 * The open conversation: one line on who it is with, what was said, which
 * alone scrolls, and at the bottom where to write or why one cannot.
 * Where the other end is a bot, its name is a button that opens the
 * bot's profile beside the conversation and closes it again (garam
 * ADR-0365); the panel is the one Bots opens.
 */
export function ThreadFrame({
  org,
  grn,
  name,
  later,
  caption,
  profile,
  whose,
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
  /** What stands under the messages; none where they were not read. */
  foot?: React.ReactNode;
  children: React.ReactNode;
}) {
  const t = useTranslator();
  const panel = useBotProfile();
  const shown = profile !== null && panel.grn === profile.grn;
  const statusOf = useStatuses([org]);
  const title = later ? (
    <Suspense fallback={name}>
      <LaterName later={later} name={name} />
    </Suspense>
  ) : (
    name
  );
  return (
    <div className="flex min-h-0 flex-1">
      <div className="flex min-w-0 flex-1 flex-col">
        <header className="flex h-16 shrink-0 items-center gap-3 border-b px-6 max-md:gap-1 max-md:px-2">
          <Button
            asChild
            variant="ghost"
            size="icon"
            className="size-11 md:hidden"
          >
            <IntentLink href={orgHref(org, "chat")} aria-label={t("chat.back")}>
              <ArrowLeft />
            </IntentLink>
          </Button>
          <ChatFace
            grn={grn}
            name={name}
            size={36}
            status={statusOf(org, grn)}
          />
          <div className="relative flex min-w-0 flex-col rounded-md px-2 py-0.5 has-[button:hover]:bg-accent max-md:min-h-11 max-md:justify-center">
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
                  className="flex min-w-0 items-center gap-0.5 outline-none after:absolute after:inset-0 after:rounded-md focus-visible:after:ring-3 focus-visible:after:ring-ring/50"
                >
                  <span className="truncate">{title}</span>
                  <ChevronRight
                    aria-hidden
                    className="size-3.75 shrink-0 text-muted-foreground"
                  />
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
        </header>
        {children}
        {foot && (
          <div className="shrink-0 px-6 pt-2 pb-5 max-md:px-3 max-md:pb-3">
            <div className="mx-auto w-full max-w-190">{foot}</div>
          </div>
        )}
      </div>
      {shown && (
        <BotProfilePanel
          key={profile.grn}
          profile={profile}
          onClose={panel.close}
        />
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
