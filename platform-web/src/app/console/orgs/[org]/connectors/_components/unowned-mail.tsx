"use client";

import type { UnownedEmail } from "@/features/orgs";
import { nameBotEmailResponsible } from "@/features/orgs/actions";
import { useTranslator } from "@/lib/messages/locale-context";

import {
  PersonChoice,
  type Person,
} from "../../../../_components/person-choice";
import {
  SettingsList,
  SettingsRow,
} from "../../../../_components/settings/frame";
import { useWrite, WriteFailure } from "../../../../_components/use-write";

/**
 * The bots whose mail nobody is responsible for, each with the choice of
 * who is from now on.
 */
export function UnownedMail({
  org,
  bots,
  people,
}: {
  org: string;
  bots: { slug: string; mail: UnownedEmail }[];
  /** Null where the members could not be read. */
  people: Person[] | null;
}) {
  const t = useTranslator();
  return (
    <>
      <p className="text-muted-foreground">{t("botMail.unowned.hint")}</p>
      {people === null && <p role="alert">{t("botMail.choicesUnread")}</p>}
      <SettingsList label={t("botMail.unowned.title")}>
        {bots.map(({ slug, mail }) => (
          <li key={mail.bot.grn}>
            <UnownedRow org={org} slug={slug} mail={mail} people={people} />
          </li>
        ))}
      </SettingsList>
    </>
  );
}

function UnownedRow({
  org,
  slug,
  mail: { bot, addresses = [] },
  people,
}: {
  org: string;
  slug: string;
  mail: UnownedEmail;
  people: Person[] | null;
}) {
  const t = useTranslator();
  const named = useWrite(nameBotEmailResponsible, { org, bot: slug });
  const listed = addresses.map((one) => one.address).join(", ");
  // A bot that is gone has no name left, and its address tells it apart.
  const name = bot.name ?? (listed || t("people.noName"));
  return (
    <SettingsRow
      title={name}
      detail={bot.name === undefined ? undefined : listed || undefined}
    >
      <WriteFailure state={named.state} />
      {people !== null && (
        <PersonChoice
          label={t("botMail.unowned.chooseFor", { name })}
          people={people}
          placeholder={t("botMail.unowned.choose")}
          warns
          pending={named.pending}
          onChoose={(responsible) => named.send({ responsible })}
        />
      )}
    </SettingsRow>
  );
}
