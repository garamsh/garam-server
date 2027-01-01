import type {
  Agent,
  Member,
  RefusableRead,
  RegisteredBot,
} from "@/features/orgs";
import type { Translate } from "@/lib/messages";

import type { Choice } from "./filter-bar";

const held = <T>(read: RefusableRead<T[]>) =>
  read.status === "ok" ? read.data : [];

/**
 * The people and bots the User filter offers: each person, with their
 * own bots after them, and then the organization's bots.
 */
export function choicesOf(
  t: Translate,
  members: RefusableRead<Member[]>,
  registered: RefusableRead<RegisteredBot[]>,
  agents: RefusableRead<Agent[]>,
): Choice[] {
  const bots = held(registered).filter((bot) => bot.state === "active");
  const people = held(members).flatMap((member) => {
    const name = member.nickname ?? t("people.noName");
    const own = bots.filter((bot) => bot.owner.grn === member.userGrn);
    const note =
      own.length === 0
        ? t("accessLog.person")
        : own.length === 1
          ? t("accessLog.personBot")
          : t("accessLog.personBots", { count: own.length });
    return [
      { grn: member.userGrn, name, note, bot: false },
      ...own.map((bot) => ({
        grn: bot.grn,
        name: bot.name,
        note: t("accessLog.botOf", { owner: name }),
        bot: true,
      })),
    ];
  });
  return [
    ...people,
    ...held(agents).map((agent) => ({
      grn: agent.grn,
      name: agent.name ?? t("accessLog.aBot"),
      note: t("accessLog.bot"),
      bot: true,
    })),
  ];
}
