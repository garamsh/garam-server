"use client";

import { LocalTime } from "@/components/local-time";
import type { Locale } from "@/lib/locale";
import { translator, type Translate } from "@/lib/messages";
import type { RegisteredBot } from "@/features/orgs";

/** How isolated a bot is, in words. */
export function isolationLabel(t: Translate, bot: RegisteredBot): string {
  return t(`registeredBots.isolation.${bot.isolation ?? "unset"}`);
}

/**
 * What the organization is told up front about a registered bot: it
 * runs on its owner's PC, which the owner and their personal bot can
 * open (garam ADR-0335), how isolated it is, and, once it was accepted,
 * that its isolation has changed since. It states and never refuses:
 * no value blocks the bot.
 */
export function BotPlace({
  bot,
  locale,
}: {
  bot: RegisteredBot;
  locale: Locale;
}) {
  const t = translator(locale);
  return (
    <div className="flex flex-col gap-1.5">
      <dl className="grid grid-cols-[max-content_1fr] gap-x-4 gap-y-1">
        <dt className="text-muted-foreground">
          {t("registeredBots.colPlace")}
        </dt>
        <dd>{t("registeredBots.place")}</dd>
        <dt className="text-muted-foreground">
          {t("registeredBots.colIsolation")}
        </dt>
        <dd>{isolationLabel(t, bot)}</dd>
      </dl>
      <p role="note">{t("registeredBots.notice")}</p>
      {bot.placeChangedAt !== undefined && (
        <p role="note">
          {t("registeredBots.placeChanged")}{" "}
          <LocalTime value={bot.placeChangedAt} locale={locale} />
        </p>
      )}
    </div>
  );
}
