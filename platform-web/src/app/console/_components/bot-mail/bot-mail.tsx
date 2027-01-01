"use client";

import { Banner } from "@garam/design/components/banner";
import type { BotEmail } from "@/features/orgs";
import { useTranslator } from "@/lib/messages/locale-context";

import { MailForm } from "./mail-form";
import { MailHead } from "./mail-head";
import { aloneText, partiesOf } from "./parties";
import type { BotMailRead } from "./read";

/**
 * A bot's mail: whether it has any, its address, whether a send waits,
 * and who reads it (ADR-0476, garam ADR-0482). Who may not set it sees
 * what it is set to. `answererShown` says that who the bot's asks go to
 * is chosen elsewhere on the page.
 */
export function BotMail({
  org,
  bot,
  read,
  answererShown,
}: {
  org: string;
  bot: string;
  read: BotMailRead;
  answererShown: boolean;
}) {
  const t = useTranslator();
  return (
    <section
      aria-labelledby="bot-mail-title"
      className="flex max-w-3xl flex-col gap-3"
    >
      {read.status === "unreachable" ? (
        <>
          <MailHead />
          <p role="alert">{t("botMail.unread")}</p>
        </>
      ) : (
        <>
          {read.choices === null ? (
            <Settings mail={read.mail} />
          ) : (
            <MailForm
              org={org}
              bot={bot}
              mail={read.mail}
              choices={read.choices}
              answererShown={answererShown}
            />
          )}
          {read.mail.sendingStopped && (
            <Banner tone="danger" title={t("mailDomains.sendingStopped")} />
          )}
        </>
      )}
    </section>
  );
}

/** The settings as they are, with nothing to change. */
function Settings({ mail }: { mail: BotEmail }) {
  const t = useTranslator();
  const responsible = partiesOf(mail.responsible && [mail.responsible], t)[0]
    ?.name;
  const readers = partiesOf(mail.readers, t).map((one) => one.name);
  const rows: [string, string][] = [];
  for (const { address } of mail.addresses ?? []) {
    rows.push([t("botMail.address"), address]);
  }
  // A value this screen does not know is shown as `ask`.
  if (mail.value !== undefined) {
    rows.push([
      t("botMail.sending"),
      t(`connections.bot.${mail.value === "allow" ? "allow" : "ask"}`),
    ]);
  }
  rows.push([
    t("connections.bot.asksGoTo"),
    responsible ?? t("connections.bot.nobody"),
  ]);
  if (mail.readers !== undefined) {
    rows.push([
      t("botMail.readers"),
      readers.length > 0 ? readers.join(", ") : aloneText(responsible, t),
    ]);
  }
  return (
    <>
      <MailHead>{t(mail.on ? "botMail.on" : "botMail.off")}</MailHead>
      <dl className="grid gap-x-4 gap-y-1 sm:grid-cols-[max-content_1fr]">
        {rows.map(([term, value]) => (
          <div key={`${term} ${value}`} className="contents">
            <dt className="text-muted-foreground">{term}</dt>
            <dd className="wrap-anywhere">{value}</dd>
          </div>
        ))}
      </dl>
    </>
  );
}
