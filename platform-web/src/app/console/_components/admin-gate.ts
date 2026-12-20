import { getSession } from "@/features/auth";
import { lookupOrgMembers } from "@/features/orgs";

import { mayAdminister } from "./shell-menu";

/**
 * Whether the caller administers the organization, read on the server
 * from their membership. Admin's first two pages list what every
 * member's policy lets them read — the organization and its members —
 * so the policy service alone would show them to a plain member; the
 * sidebar's menu hides Admin from one, and this is what keeps the address
 * from opening it (ADR-0271). A caller whose role was not read is
 * refused, as the menu fails closed, but a read that never answered
 * is its own state so that it is not said as a refusal.
 */
export async function readAdminGate(
  org: string,
): Promise<"admin" | "refused" | "unreachable"> {
  const [session, members] = await Promise.all([
    getSession(),
    lookupOrgMembers(org),
  ]);
  if (session.status === "unreachable" || members.status === "unreachable") {
    return "unreachable";
  }
  if (session.status !== "signed-in" || members.status === "forbidden") {
    return "refused";
  }
  const me = members.data.find((member) => member.userGrn === session.user.grn);
  return mayAdminister(me?.role) ? "admin" : "refused";
}
