"use client";

import { MessageSquare } from "lucide-react";
import Link from "next/link";
import { useEffect, useRef, useState } from "react";

import { BotAvatar } from "@garam/design/components/bot-avatar";
import { lookOfAnswer, type AnsweredLook } from "@garam/design/lib/bot-look";
import { StatusDot, type StatusTone } from "@/components/status-dot";
import { useTranslator } from "@/lib/messages/locale-context";
import {
  PlaceTag as Tag,
  ProfilePanel,
  ProfileTop,
} from "@garam/design/bots/profile.tsx";
import { usePanelWidth } from "@garam/design/chat/panel.tsx";
import { Button } from "@garam/design/ui/button";

import { BotWords } from "./bot-words";
import { usePanelKeys } from "./panel-keys";

/**
 * Where a bot runs, as the Bots table and the profile tell it
 * (garam ADR-0365): a member's PC, or a cluster of the organization.
 */
export type BotPlace = "pc" | "cluster";

/** What the profile panel shows of one bot, decided on the server. */
export type BotProfile = {
  grn: string;
  name: string;
  /** How the bot is; none where nothing says. */
  state?: { tone: StatusTone; label: string; working?: boolean };
  /** The sentence saying what makes the state so; none where it says all. */
  detail: string | null;
  place: BotPlace;
  /** The cluster's name where it is one; none for a PC. */
  placeName: string | null;
  /** The member who owns the bot, for a bot registered from a PC. */
  owner: string | null;
  /** What that member chose for it to look like. */
  look?: AnsweredLook | null;
  /** Where its chat opens; none on Chat itself, which holds it. */
  chatHref: string | null;
  // Where a member's bot, which does not chat, is written to.
  writeHref?: string;
  /** Its own page, where it has one. */
  settingsHref: string | null;
};

/** Where a bot runs in words: the cluster's name, else its kind. */
export function placeText(
  place: BotPlace,
  name: string | null,
  t: ReturnType<typeof useTranslator>,
): string {
  return name ?? placeKind(place, t);
}

function placeKind(
  place: BotPlace,
  t: ReturnType<typeof useTranslator>,
): string {
  return t(place === "pc" ? "botProfile.place.pc" : "botProfile.place.cluster");
}

/**
 * Where a bot runs as one small chip beside its state: the icon says the
 * kind, and the words name the cluster where it is one.
 */
export function PlaceTag({
  place,
  name,
}: {
  place: BotPlace;
  name?: string | null;
}) {
  const t = useTranslator();
  return (
    <Tag
      place={place}
      label={placeText(place, name ?? null, t)}
      title={placeKind(place, t)}
    />
  );
}

/**
 * The panel a bot's name opens, beside the table or the conversation
 * (garam ADR-0365): the same one from either. `beside` is one standing
 * in the screen's own row, as in a chat; else it stands at the window's
 * right edge and the screen keeps its width free where there is room.
 */
export function BotProfilePanel({
  profile,
  avatar,
  actions,
  setting,
  onClose,
  beside = false,
}: {
  profile: BotProfile;
  /** The bot drawn, where a look was chosen for it. */
  avatar?: React.ReactNode;
  /** What can be done with it besides what the profile links to. */
  actions?: React.ReactNode;
  /** What the reader sets of it here, under what it is. */
  setting?: React.ReactNode;
  onClose: () => void;
  beside?: boolean;
}) {
  const t = useTranslator();
  const panel = usePanelKeys(onClose);
  const [width] = usePanelWidth();

  return (
    <BotWords>
      {!beside && (
        <div
          aria-hidden
          className="hidden shrink-0 xl:block"
          // The screen keeps 480, as beside a chat; the panel stands
          // over it where the room is short.
          style={{ width: `min(${width}px, max(0px, 100% - 480px))` }}
        />
      )}
      <ProfilePanel
        ref={panel}
        name={profile.name}
        close={onClose}
        className={
          beside
            ? undefined
            : "fixed inset-y-0 right-0 z-40 shadow-xl max-lg:fixed max-lg:z-40 xl:shadow-none"
        }
      >
        <ProfileTop
          avatar={
            avatar ?? (
              <BotAvatar
                botId={profile.grn}
                look={
                  profile.look
                    ? lookOfAnswer(profile.look, profile.grn)
                    : undefined
                }
                size={72}
              />
            )
          }
          name={profile.name}
          state={
            profile.state && (
              <StatusDot {...profile.state} className="text-[13px]" />
            )
          }
          place={<PlaceTag place={profile.place} name={profile.placeName} />}
          actions={
            (actions ||
              profile.chatHref ||
              profile.writeHref ||
              profile.settingsHref) && (
              <>
                {profile.chatHref && (
                  <Button
                    asChild
                    size="sm"
                    className="bg-brand text-brand-foreground hover:bg-brand/80 max-sm:h-11"
                  >
                    <Link href={profile.chatHref}>
                      <MessageSquare aria-hidden />
                      {t("botProfile.chat")}
                    </Link>
                  </Button>
                )}
                {profile.writeHref && (
                  <Button
                    asChild
                    size="sm"
                    className="bg-brand text-brand-foreground hover:bg-brand/80 max-sm:h-11"
                  >
                    <Link href={profile.writeHref}>
                      <MessageSquare aria-hidden />
                      {t("seat.mail")}
                    </Link>
                  </Button>
                )}
                {profile.settingsHref && (
                  <Button
                    asChild
                    size="sm"
                    variant="outline"
                    className="max-sm:h-11"
                  >
                    <Link href={profile.settingsHref}>
                      {t("botProfile.settings")}
                    </Link>
                  </Button>
                )}
                {actions}
              </>
            )
          }
        >
          {profile.detail && (
            <p className="text-sm text-muted-foreground">{profile.detail}</p>
          )}
        </ProfileTop>
        {profile.owner && (
          <dl className="grid grid-cols-[max-content_1fr] gap-x-4 gap-y-1.5 px-5 py-4 text-sm">
            <dt className="text-muted-foreground">{t("botProfile.owner")}</dt>
            <dd className="wrap-anywhere">{profile.owner}</dd>
          </dl>
        )}
        {setting}
      </ProfilePanel>
    </BotWords>
  );
}

/**
 * Which bot's profile is open, and the control that opened it, so
 * closing it gives focus back there (the control marks itself with
 * `data-bot-opener`, the bot's GRN). Opening another bot's moves the
 * panel to it and the way back to that one's control.
 */
export function useBotProfile(initial: string | null = null) {
  const [grn, setGrn] = useState<string | null>(initial);
  // The address names the bot to open (`?bot=`): a change of it opens
  // that one, or closes the panel where it names none.
  const [named, setNamed] = useState(initial);
  if (named !== initial) {
    setNamed(initial);
    setGrn(initial);
  }
  const opener = useRef<{ grn: string; element: HTMLElement } | null>(null);
  const giveBack = useRef(false);
  // Focus goes back once the panel, which held it, has left the page. A
  // table redraws its cells, so the opener is found again by its bot
  // where the element that opened it is gone.
  useEffect(() => {
    if (grn !== null || !giveBack.current) return;
    giveBack.current = false;
    const from = opener.current;
    opener.current = null;
    if (!from) return;
    const target = from.element.isConnected
      ? from.element
      : Array.from(
          document.querySelectorAll<HTMLElement>("[data-bot-opener]"),
        ).find((element) => element.dataset.botOpener === from.grn);
    target?.focus();
  }, [grn]);
  return {
    grn,
    open(next: string, from: HTMLElement) {
      opener.current = { grn: next, element: from };
      setGrn(next);
    },
    close() {
      giveBack.current = true;
      setGrn(null);
    },
  };
}
