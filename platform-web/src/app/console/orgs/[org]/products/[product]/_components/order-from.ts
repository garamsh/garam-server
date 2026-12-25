import {
  isPerson,
  personNames,
  slugFromGrn,
  type Member,
  type RefusableRead,
} from "@/features/orgs";
import type { Translate } from "@/lib/messages";

/**
 * Who placed an order, by name where they are in the maker's
 * organization. Anybody may order, so one who is not has not left it,
 * and garam gives the maker no name: they are said as the orderer.
 */
export function ordererName(
  t: Translate,
  who: string,
  members: RefusableRead<Member[]>,
): string {
  const listed =
    !isPerson(who) ||
    (members.status === "ok" &&
      members.data.some((member) => member.userGrn === who));
  return listed ? personNames(t, members)(who) : t("products.orders.orderer");
}

/** Who an order is from: a person, an organization or a bot, by name. */
export function fromLabel(
  t: Translate,
  kind: "me" | "organization" | "bot",
  who: string,
  members: RefusableRead<Member[]>,
): string {
  return kind === "me"
    ? t("products.orders.fromPerson", { who: ordererName(t, who, members) })
    : kind === "organization"
      ? t("products.orders.fromOrganization", { who: slugFromGrn(who) })
      : t("products.orders.fromBot", { who: slugFromGrn(who) });
}
