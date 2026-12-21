"use client";

import { MessageSquare, Monitor, Server, X } from "lucide-react";
import Link from "next/link";
import { useEffect, useRef, useState } from "react";

import { StatusDot, type StatusTone } from "@/components/status-dot";
import { useTranslator } from "@/lib/messages/locale-context";
import { BotAvatar } from "@garam/design/components/bot-avatar";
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

/**
 * The character a bot is drawn as: the one its name picks, as the desktop
 * draws it, so a bot is the same character wherever it is listed.
 */
export function BotLookAvatar({ name, size }: { name: string; size: number }) {
  return <BotAvatar botId={name} size={size} />;
}

/** Where a bot runs in words: its kind, and the cluster's name. */
export function placeText(
  place: BotPlace,
  name: string | null,
  t: ReturnType<typeof useTranslator>,
): string {
  const kind = t(
    place === "pc" ? "botProfile.place.pc" : "botProfile.place.cluster",
  );
  return name ? `${kind} · ${name}` : kind;
}

/**
 * Where a bot runs as one small chip beside its state: its kind, and
 * the cluster's name where it is one ("Org cluster · home-lab").
 */
export function PlaceTag({
  place,
  name,
}: {
  place: BotPlace;
  name?: string | null;
}) {
  const t = useTranslator();
  const Icon = place === "pc" ? Monitor : Server;
  return (
    <span
      data-place={place}
      className="inline-flex h-5 max-w-full min-w-0 items-center gap-1 rounded-full bg-muted px-2 text-xs font-medium whitespace-nowrap text-muted-foreground"
    >
      <Icon aria-hidden className="size-3 shrink-0" />
      <span className="truncate">{placeText(place, name ?? null, t)}</span>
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
      if (event.isComposing || event.keyCode === 229) return;
      // An Escape in a field is the field's, as on the desktop.
      const from = event.target;
      if (
        from instanceof HTMLElement &&
        from.closest("input, textarea, select, [contenteditable]")
      ) {
        return;
      }
      close.current();
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, []);

  return (
    <>
      {/* Where the screen is wide enough the panel stands beside the
          list, which keeps its room; narrower, it covers it. */}
      <div aria-hidden className="hidden w-80 shrink-0 xl:block" />
      <aside
        ref={panel}
        tabIndex={-1}
        aria-label={`${t("botProfile.title")}: ${profile.name}`}
        className="fixed inset-y-0 right-0 z-40 flex w-full flex-col border-l bg-background shadow-xl outline-none sm:w-90 xl:shadow-none"
      >
        <div className="flex h-12 shrink-0 items-center justify-between border-b pr-2 pl-5 text-sm font-semibold">
          {t("botProfile.title")}
          <Button
            type="button"
            variant="ghost"
            size="icon"
            className="max-sm:size-11"
            aria-label={t("botProfile.close")}
            title={t("botProfile.close")}
            onClick={onClose}
          >
            <X aria-hidden />
          </Button>
        </div>
        <div className="min-h-0 flex-1 overflow-y-auto">
          <div className="flex flex-col items-center gap-1.5 border-b px-5 pt-5 pb-4 text-center">
            <BotLookAvatar name={profile.name} size={72} />
            <h2 className="mt-1 text-lg font-semibold wrap-anywhere">
              {profile.name}
            </h2>
            <div className="flex max-w-full flex-wrap items-center justify-center gap-2 text-[13px] text-muted-foreground">
              <StatusDot {...profile.state} className="text-[13px]" />
              <PlaceTag place={profile.place} name={profile.placeName} />
            </div>
            {profile.detail && (
              <p className="text-sm text-muted-foreground">{profile.detail}</p>
            )}
            {(profile.chatHref || profile.settingsHref) && (
              <div className="mt-2 flex flex-wrap justify-center gap-2">
                {profile.chatHref && (
                  <Button asChild size="sm" className="max-sm:h-11">
                    <Link href={profile.chatHref}>
                      <MessageSquare aria-hidden />
                      {t("botProfile.chat")}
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
              </div>
            )}
          </div>
          {profile.owner && (
            <dl className="grid grid-cols-[max-content_1fr] gap-x-4 gap-y-1.5 px-5 py-4 text-sm">
              <dt className="text-muted-foreground">{t("botProfile.owner")}</dt>
              <dd className="wrap-anywhere">{profile.owner}</dd>
            </dl>
          )}
        </div>
      </aside>
    </>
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
