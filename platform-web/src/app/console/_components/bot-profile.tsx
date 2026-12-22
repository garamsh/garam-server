"use client";

import { ArrowLeft, MessageSquare, Monitor, Server, X } from "lucide-react";
import Link from "next/link";
import { useEffect, useRef, useState } from "react";

import { BotLookAvatar } from "@/components/bot-look-avatar";
import { StatusDot, type StatusTone } from "@/components/status-dot";
import { readBotPanel, type ReadBotPanelResult } from "@/features/orgs/actions";
import { slugFromGrn } from "@/lib/grn";
import { useTranslator } from "@/lib/messages/locale-context";
import { Button } from "@garam/design/ui/button";

import { BotMenu } from "./bot-panel/bot-menu";
import { PanelBody } from "./bot-panel/panel-body";
import { orgHref } from "./navigation";

/**
 * Where a bot runs, as the Bots table and the profile tell it
 * (garam ADR-0365): a member's PC, or a cluster of the organization.
 */
export type BotPlace = "pc" | "cluster";

/** What the profile panel shows of one bot, decided on the server. */
export type BotProfile = {
  org: string;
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
  /** What its cluster said of a setup it refused; null where nothing. */
  clusterMessage: string | null;
};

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
  const slug = slugFromGrn(profile.grn);
  const [loaded, setLoaded] = useState<ReadBotPanelResult | null>(null);
  const [attempt, setAttempt] = useState(0);
  useEffect(() => {
    let live = true;
    readBotPanel(profile.org, slug).then(
      (result) => live && setLoaded(result),
      () => live && setLoaded({ status: "unreachable" }),
    );
    return () => {
      live = false;
    };
    // The name is read again with the rest after a rename, which the
    // rename dialog starts from.
  }, [profile.org, slug, profile.name, attempt]);
  const panelData = loaded?.status === "ok" ? loaded.panel : null;
  const record = panelData?.record;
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
      <div aria-hidden className="hidden w-90 shrink-0 xl:block" />
      <aside
        ref={panel}
        tabIndex={-1}
        aria-label={`${t("botProfile.title")}: ${profile.name}`}
        className="fixed inset-y-0 right-0 z-40 flex w-full flex-col border-l bg-background shadow-xl outline-none focus-visible:ring-0 sm:w-90 xl:shadow-none"
      >
        <div className="flex h-16 shrink-0 items-center gap-2 border-b pr-3 pl-5 text-sm font-semibold max-sm:pl-2">
          <Button
            type="button"
            variant="ghost"
            size="icon"
            className="size-11 sm:hidden"
            aria-label={t("botProfile.close")}
            title={t("botProfile.close")}
            onClick={onClose}
          >
            <ArrowLeft aria-hidden />
          </Button>
          <span className="flex-1">{t("botProfile.title")}</span>
          <Button
            type="button"
            variant="ghost"
            size="icon-sm"
            className="max-sm:hidden"
            aria-label={t("botProfile.close")}
            title={t("botProfile.close")}
            onClick={onClose}
          >
            <X aria-hidden />
          </Button>
        </div>
        <div className="min-h-0 flex-1 overflow-y-auto p-5 max-sm:p-4">
          <div className="flex flex-col items-center gap-1 pb-4 text-center">
            <BotLookAvatar name={profile.name} size={88} />
            <h2 className="mt-2 text-lg font-semibold wrap-anywhere">
              {profile.name}
            </h2>
            <div className="flex max-w-full flex-wrap items-center justify-center gap-1.5 text-xs text-muted-foreground">
              <StatusDot {...profile.state} className="text-xs" />
              <span className="wrap-anywhere">
                · {placeText(profile.place, profile.placeName, t)}
              </span>
            </div>
            <div className="mt-3 flex flex-wrap justify-center gap-2">
              {profile.chatHref && (
                <Button asChild size="sm" className="max-sm:h-11">
                  <Link href={profile.chatHref}>
                    <MessageSquare aria-hidden />
                    {t("botProfile.chat")}
                  </Link>
                </Button>
              )}
              <BotMenu
                org={profile.org}
                agent={slug}
                botName={profile.name}
                settingsHref={
                  panelData?.settings
                    ? orgHref(profile.org, `agents/${slug}/settings`)
                    : null
                }
                rename={
                  record
                    ? {
                        name: record.agent.name ?? null,
                        denied: record.renameDenied
                          ? t("agentPage.renameDenied")
                          : null,
                      }
                    : null
                }
              />
            </div>
          </div>
          {loaded === null && (
            <p role="status" className="border-t py-3.5 text-muted-foreground">
              {t("botProfile.loading")}
            </p>
          )}
          {loaded?.status === "unreachable" && (
            <div className="flex flex-col items-start gap-2 border-t py-3.5 text-sm">
              <p role="alert">{t("botProfile.unreadProfile")}</p>
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="max-sm:h-11"
                onClick={() => {
                  setLoaded(null);
                  setAttempt((n) => n + 1);
                }}
              >
                {t("botProfile.retry")}
              </Button>
            </div>
          )}
          <PanelBody
            profile={profile}
            panel={panelData}
            runsOn={placeText(profile.place, profile.placeName, t)}
          />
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
