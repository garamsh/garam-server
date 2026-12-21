"use client";

import { Monitor, Server, X } from "lucide-react";
import Link from "next/link";
import { useEffect, useRef, useState } from "react";

import { MemberMark } from "@/components/member-mark";
import { StatusDot, type StatusTone } from "@/components/status-dot";
import { useTranslator } from "@/lib/messages/locale-context";
import { Button } from "@garam/design/ui/button";

/**
 * Where a bot runs, as the Bots table and the profile tell it
 * (garam ADR-0365): a member's PC, or a cluster of the organization.
 */
export type BotPlace = "pc" | "cluster";

/** What the profile panel shows of one bot, decided on the server. */
export type BotProfile = {
  grn: string;
  name: string;
  state: { tone: StatusTone; label: string };
  /** The sentence saying what makes the state so; none where it says all. */
  detail: string | null;
  place: BotPlace;
  /** The cluster's name where it is one; none for a PC. */
  placeName: string | null;
  /** The member who owns the bot, for a bot registered from a PC. */
  owner: string | null;
  /** Where its chat opens; none on Chat itself, which holds it. */
  chatHref: string | null;
  /** Its own page, where it has one. */
  settingsHref: string | null;
};

/** Where a bot runs as a small attribute beside its state. */
export function PlaceTag({ place }: { place: BotPlace }) {
  const t = useTranslator();
  const Icon = place === "pc" ? Monitor : Server;
  return (
    <span
      data-place={place}
      className="inline-flex items-center gap-1 rounded-md bg-muted px-1.5 py-0.5 text-xs whitespace-nowrap text-muted-foreground"
    >
      <Icon aria-hidden className="size-3" />
      {t(place === "pc" ? "botProfile.place.pc" : "botProfile.place.cluster")}
    </span>
  );
}

/**
 * The panel a bot's name opens, beside the table or the conversation
 * (garam ADR-0365): the same one from either. It takes focus as it
 * opens, and Escape closes it, unless something over it (a menu, a
 * dialog) took the key first: those prevent its default as they close,
 * and a key that ends an input method's composition is theirs too.
 */
export function BotProfilePanel({
  profile,
  onClose,
}: {
  profile: BotProfile;
  onClose: () => void;
}) {
  const t = useTranslator();
  const panel = useRef<HTMLElement>(null);
  const close = useRef(onClose);
  useEffect(() => {
    close.current = onClose;
  });
  useEffect(() => {
    panel.current?.focus();
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== "Escape" || event.defaultPrevented) return;
      if (event.isComposing) return;
      close.current();
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, []);

  // A PC bot's tag already says where it runs; a cluster's is named.
  const where =
    profile.place === "cluster"
      ? (profile.placeName ?? t("botProfile.place.cluster"))
      : null;
  return (
    <aside
      ref={panel}
      tabIndex={-1}
      aria-label={`${t("botProfile.title")}: ${profile.name}`}
      className="fixed inset-0 z-40 flex flex-col gap-5 overflow-y-auto bg-background p-4 outline-none lg:static lg:inset-auto lg:z-auto lg:w-80 lg:shrink-0 lg:self-start lg:rounded-xl lg:border"
    >
      <div className="flex items-center justify-between gap-2">
        <h2 className="text-sm font-medium text-muted-foreground">
          {t("botProfile.title")}
        </h2>
        <Button
          type="button"
          variant="ghost"
          size="icon"
          aria-label={t("botProfile.close")}
          onClick={onClose}
        >
          <X aria-hidden />
        </Button>
      </div>
      <div className="flex flex-col items-center gap-2 text-center">
        <MemberMark
          kind="agent"
          name={profile.name}
          className="size-14 text-lg"
        />
        <p className="text-lg font-semibold wrap-anywhere">{profile.name}</p>
        <div className="flex flex-wrap items-center justify-center gap-2">
          <StatusDot {...profile.state} />
          <PlaceTag place={profile.place} />
        </div>
        {profile.detail && (
          <p className="text-sm text-muted-foreground">{profile.detail}</p>
        )}
      </div>
      {(profile.chatHref || profile.settingsHref) && (
        <div className="flex flex-wrap justify-center gap-2">
          {profile.chatHref && (
            <Button asChild size="sm">
              <Link href={profile.chatHref}>{t("botProfile.chat")}</Link>
            </Button>
          )}
          {profile.settingsHref && (
            <Button asChild size="sm" variant="outline">
              <Link href={profile.settingsHref}>
                {t("botProfile.settings")}
              </Link>
            </Button>
          )}
        </div>
      )}
      {(where || profile.owner) && (
        <dl className="grid grid-cols-[max-content_1fr] gap-x-4 gap-y-1.5 border-t pt-4 text-sm">
          {where && (
            <>
              <dt className="text-muted-foreground">
                {t("botProfile.runsOn")}
              </dt>
              <dd className="wrap-anywhere">{where}</dd>
            </>
          )}
          {profile.owner && (
            <>
              <dt className="text-muted-foreground">{t("botProfile.owner")}</dt>
              <dd className="wrap-anywhere">{profile.owner}</dd>
            </>
          )}
        </dl>
      )}
    </aside>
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
