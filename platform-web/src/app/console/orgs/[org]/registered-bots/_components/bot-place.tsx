"use client";

import { LocalTime } from "@/components/local-time";
import type { Locale } from "@/lib/locale";
import { translator, type Translate } from "@/lib/messages";
import type { RegisteredBot } from "@/features/orgs";

/** Where a bot runs, in words: never the server's own sentence. */
export function placeLabel(t: Translate, bot: RegisteredBot): string {
  return t(`registeredBots.runsOn.${bot.runsOn ?? "unset"}`);
}

/** How isolated a bot is, in words. */
export function isolationLabel(t: Translate, bot: RegisteredBot): string {
  return t(`registeredBots.isolation.${bot.isolation ?? "unset"}`);
}

/**
 * What the organization is told up front about a registered bot: where
 * it runs and who can open it, how isolated it is, and, once it was
 * accepted, that its place has changed since. It states and never
 * refuses: no value of either blocks the bot.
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
        <dd>{placeLabel(t, bot)}</dd>
        <dt className="text-muted-foreground">
          {t("registeredBots.colIsolation")}
        </dt>
        <dd>{isolationLabel(t, bot)}</dd>
      </dl>
      {bot.runsOn !== undefined && (
        <p role="note">{t(`registeredBots.notice.${bot.runsOn}`)}</p>
      )}
      {bot.placeChangedAt !== undefined && (
        <p role="note">
          {t("registeredBots.placeChanged")}{" "}
          <LocalTime value={bot.placeChangedAt} locale={locale} />
        </p>
      )}
    </div>
  );
}
