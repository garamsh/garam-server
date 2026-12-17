import type { Translate } from "@/lib/messages";

/** A member's role in an organization, as garam names it. */
export type OrgRole = "owner" | "admin" | "member";

/**
 * How a role is named in a language. It is kept out of the client
 * module that reads the caller's role, so that a server page can call
 * it too.
 */
export function roleLabel(t: Translate, role: OrgRole): string {
  return t(`shared.role.${role}`);
}
