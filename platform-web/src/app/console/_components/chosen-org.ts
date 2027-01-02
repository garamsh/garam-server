import { cookies } from "next/headers";

import { CHOSEN_ORG_COOKIE } from "@/lib/chosen-org";

import type { ConsoleOrg } from "./navigation";

/**
 * The organization the organization-less screens show: the one last
 * opened where the caller still belongs to it, else their first, or
 * none where they belong to none. The cookie alone decides nothing.
 */
export async function chooseOrg(
  orgs: readonly ConsoleOrg[],
): Promise<string | null> {
  const last = (await cookies()).get(CHOSEN_ORG_COOKIE)?.value;
  return (orgs.find((org) => org.slug === last) ?? orgs[0])?.slug ?? null;
}

/**
 * The organization a signed-in visitor is taken into: their only one,
 * else the one last opened where they still belong to it. None where
 * that is not known, which is when the list is shown; unlike
 * `chooseOrg` it never guesses at the first.
 */
export async function entryOrg(
  orgs: readonly ConsoleOrg[],
): Promise<string | null> {
  if (orgs.length === 1) return orgs[0].slug;
  const last = (await cookies()).get(CHOSEN_ORG_COOKIE)?.value;
  return orgs.find((org) => org.slug === last)?.slug ?? null;
}
