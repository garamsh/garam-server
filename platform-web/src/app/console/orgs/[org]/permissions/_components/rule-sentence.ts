import type { IamRoleLink } from "@/features/orgs";
import { parseGrn } from "@/lib/grn";
import type { Translate } from "@/lib/messages";

/** The names of people, teams and projects, each by GRN. */
export type RuleNames = Readonly<Record<string, string>>;

/**
 * What a role link says, in the person's words, or null where it names
 * something the screen cannot, or has a shape the platform does not
 * write. Nothing is guessed: a sentence says exactly the principal, the
 * role and the resource.
 */
export function ruleSentence(
  t: Translate,
  { role, scope, principal, resource }: IamRoleLink,
  names: RuleNames,
): string | null {
  const who = parseGrn(principal)?.serviceType;
  const what = parseGrn(resource)?.serviceType;
  const name = names[principal];
  if (name === undefined) return null;
  const values = { name, role: t(`permissions.link.role.${role}`) };

  if (scope === "organization" && what === "org") {
    if (who === "user") return t("permissions.sentence.member", values);
    if (who === "group") return t("permissions.sentence.teamInOrg", values);
    return null;
  }
  if (scope !== "team-or-project") return null;
  if (principal === resource) {
    if (who === "group") return t("permissions.sentence.ownTeam", values);
    if (who === "project") return t("permissions.sentence.ownProject", values);
    return null;
  }
  const project = names[resource];
  if (who === "group" && what === "project" && project !== undefined) {
    return t("permissions.sentence.teamInProject", { ...values, project });
  }
  return null;
}
