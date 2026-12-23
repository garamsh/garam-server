import { Time } from "@/components/time";
import type { BotModelUsageMonth, RefusableRead } from "@/features/orgs";
import type { Locale } from "@/lib/locale";
import type { Translate } from "@/lib/messages";

import { Section } from "../../../../../_components/section";

/**
 * An org bot's model usage this month, by model and route, as its
 * cluster's egress gateway reported it (garam#3103), worded as the
 * desktop's Secrets screen words a bot's usage (ADR-0304): information,
 * never a plan's limit. `usage` is the organization's month; the card
 * shows the lines of `bot` alone, and says so where the read was refused
 * or did not answer rather than showing nothing.
 */
export function BotModelUsageCard({
  usage,
  bot,
  t,
  locale,
}: {
  usage: RefusableRead<BotModelUsageMonth>;
  bot: string;
  t: Translate;
  locale: Locale;
}) {
  const number = new Intl.NumberFormat(locale);
  const counted = (
    word: "requests" | "tokensIn" | "tokensOut" | "limitsReached",
    count: number,
  ) =>
    t(`botModelUsage.${word}.${count === 1 ? "one" : "other"}`, {
      count: number.format(count),
    });
  const body = () => {
    if (usage.status === "forbidden") {
      return (
        <p className="text-muted-foreground">{t("botModelUsage.refused")}</p>
      );
    }
    if (usage.status !== "ok") {
      return (
        <p className="text-muted-foreground">{t("botModelUsage.unread")}</p>
      );
    }
    const lines = usage.data.models.filter((line) => line.bot === bot);
    if (lines.length === 0) {
      return <p className="text-muted-foreground">{t("botModelUsage.none")}</p>;
    }
    return (
      <>
        <p className="text-xs text-muted-foreground">
          {t("botModelUsage.period", { since: usage.data.period })}
        </p>
        <ul className="flex flex-col gap-2">
          {lines.map((line) => (
            <li key={`${line.route}/${line.model}`} className="flex flex-col">
              <span className="wrap-anywhere font-medium">
                {t("botModelUsage.model", {
                  model: line.model,
                  route: line.route,
                })}
              </span>
              <span>
                {t("botModelUsage.usageLine", {
                  requests: counted("requests", line.requests),
                  input: counted("tokensIn", line.inputTokens),
                  output: counted("tokensOut", line.outputTokens),
                  refused: number.format(line.refused),
                })}
              </span>
              {line.limits > 0 && line.lastLimitAt !== undefined && (
                <span className="text-muted-foreground">
                  {counted("limitsReached", line.limits)}{" "}
                  <Time value={line.lastLimitAt} />
                </span>
              )}
            </li>
          ))}
        </ul>
        <p className="text-xs text-muted-foreground">
          {t("botModelUsage.note")}
        </p>
      </>
    );
  };
  return (
    <Section
      region
      className="rounded-xl border bg-card p-4"
      title={t("botModelUsage.title")}
    >
      <div className="flex flex-col gap-3">{body()}</div>
    </Section>
  );
}
