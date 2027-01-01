"use client";

import type { BotAnswerer } from "@/features/orgs";
import { setBotAnswerer } from "@/features/orgs/actions";
import { useTranslator } from "@/lib/messages/locale-context";

import { PersonChoice, type Person } from "../person-choice";
import { useWrite, WriteFailure } from "../use-write";

/**
 * Who a bot's asks go to, its connectors' and its mail's alike, with the
 * choice of another where garam lets one be named.
 */
export function Answerer({
  org,
  bot,
  answerer: { answerer, settable, hasEmail },
  members,
  warn = false,
}: {
  org: string;
  bot: string;
  answerer: BotAnswerer;
  members: Person[];
  /** Set where a call would be asked and nobody answers. */
  warn?: boolean;
}) {
  const t = useTranslator();
  const named = useWrite(setBotAnswerer, { org, bot });
  return (
    <section
      aria-labelledby="bot-answerer-title"
      className="flex flex-col gap-2"
    >
      <h3 id="bot-answerer-title" className="font-medium">
        {t("connections.bot.asksGoTo")}
      </h3>
      {settable ? (
        <PersonChoice
          label={t("connections.bot.asksGoTo")}
          chosen={answerer && { grn: answerer.id, name: answerer.name }}
          people={members}
          placeholder={t("connections.bot.nobody")}
          // Only what garam says has no mail skips the notice.
          warns={hasEmail !== false}
          pending={named.pending}
          onChoose={(grn) => named.send({ answerer: grn })}
        />
      ) : (
        <p>{answerer?.name ?? t("connections.bot.nobody")}</p>
      )}
      {warn && (
        <p className="text-muted-foreground">
          {t("connections.bot.unanswered")}
        </p>
      )}
      <WriteFailure state={named.state} />
    </section>
  );
}
