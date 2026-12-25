import { parseGrn, slugFromGrn } from "@/lib/grn";
import type { Translate } from "@/lib/messages";

import type { Member, RefusableRead } from "./api/orgs";

/** Whether a GRN is a person's. */
export function isPerson(grn: string): boolean {
  return parseGrn(grn)?.serviceType === "user";
}

/**
 * How a screen names who a GRN is of, read from the organization's
 * `members`. A person who is not among them has left and is said as
 * that, with no identifier in the name's place (garam ADR-0420 decision
 * 9); where the members were not read the name is said to be missing,
 * since nothing says who left. What is not a person keeps its
 * identifier.
 */
export function personNames(
  t: Translate,
  members: RefusableRead<Member[]>,
): (grn: string) => string {
  const names = new Map(
    members.status === "ok"
      ? members.data.map((member) => [
          member.userGrn,
          member.nickname ?? t("people.noName"),
        ])
      : [],
  );
  return (grn) => {
    if (!isPerson(grn)) return slugFromGrn(grn);
    return (
      names.get(grn) ??
      t(
        members.status === "ok"
          ? "people.formerMember"
          : "teamMember.name.unavailable",
      )
    );
  };
}
