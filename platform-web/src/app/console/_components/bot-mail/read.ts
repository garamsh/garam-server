import "server-only";

import {
  getBotAnswerer,
  getBotEmail,
  lookupGroups,
  lookupOrgMembers,
  type BotAnswerer,
  type BotEmail,
} from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { checkPermissions } from "@/lib/permission-check";

import { readable } from "../../orgs/[org]/connectors/mail-domains/_components/domain-name";
import type { Person } from "../person-choice";

/** A domain an address can be chosen at, as garam and a person name it. */
export type MailDomain = { id: string; name: string; label: string };

/** What who may set a bot's mail chooses from. */
export type MailChoices = {
  domains: MailDomain[];
  /** Whether this person may connect a domain, or null while one is there. */
  connects: boolean | null;
  people: Person[];
  teams: Person[];
  /** Set where the people or the teams could not be read. */
  unread: boolean;
  /** Who the bot's asks go to, or null where that could not be read. */
  answerer: BotAnswerer | null;
};

export type BotMailRead =
  | { status: "unreachable" }
  | {
      status: "ok";
      mail: BotEmail;
      /** Null where the caller may not set the bot's mail. */
      choices: MailChoices | null;
    };

/**
 * What a bot's mail is drawn from, or null where there is nothing to
 * show: a garam with no mail service, a bot that can have none, and one
 * whose mail is off for a caller with no part in it.
 */
export async function readBotMail(
  org: string,
  bot: string,
): Promise<BotMailRead | null> {
  const read = await getBotEmail(org, bot);
  if (read.status === "unreachable") return { status: "unreachable" };
  if (read.status !== "ok") return null;
  const mail = read.data;
  // Who has no part in it is answered whether it is on and nothing of
  // how it is set.
  if (!mail.on && mail.value === undefined) return null;
  if (!mail.mayConfigure) return { status: "ok", mail, choices: null };
  const domains = (mail.domains ?? []).map(({ id, name }) => ({
    id,
    name,
    label: readable(name),
  }));
  const [answerer, members, groups, may, locale] = await Promise.all([
    getBotAnswerer(org, bot),
    lookupOrgMembers(org),
    lookupGroups(org),
    domains.length === 0
      ? checkPermissions(org, {
          connect: { action: "iam:email-domain.manage" },
        })
      : null,
    readLocale(),
  ]);
  const t = translator(locale);
  return {
    status: "ok",
    mail,
    choices: {
      domains,
      connects: may && may.get("connect") !== "denied",
      people:
        members.status === "ok"
          ? members.data
              .filter((member) => member.suspendedAt === undefined)
              .map((member) => ({
                grn: member.userGrn,
                name: member.nickname ?? t("people.noName"),
              }))
          : [],
      teams:
        groups.status === "ok"
          ? groups.data.map(({ grn, name }) => ({ grn, name }))
          : [],
      unread: members.status !== "ok" || groups.status !== "ok",
      answerer: answerer.status === "ok" ? answerer.data : null,
    },
  };
}
