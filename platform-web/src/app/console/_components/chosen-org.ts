import { cookies } from "next/headers";
import { redirect } from "next/navigation";

import { CHOSEN_ORG_COOKIE } from "@/lib/chosen-org";

import { listConsoleOrgs } from "./console-orgs";
import { orgHref, type ConsoleOrg } from "./navigation";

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
 * The organization the console opens on: the only one, else the one
 * last opened where the caller still belongs to it, else none, and the
 * caller picks from the list.
 */
export async function knownOrg(
  orgs: readonly ConsoleOrg[],
): Promise<string | null> {
  if (orgs.length === 1) return orgs[0].slug;
  const last = (await cookies()).get(CHOSEN_ORG_COOKIE)?.value;
  return orgs.find((org) => org.slug === last)?.slug ?? null;
}

/**
 * Sends an upper group's address that names no organization to the same
 * address naming the chosen one, so what is on screen is in the address
 * and another tab's choice does not change it. A caller with none, or a
 * list that was not read, goes to the organizations.
 */
export async function redirectToChosenOrg(
  section: "chat" | "mail",
  search: Record<string, string | string[] | undefined>,
): Promise<never> {
  const list = await listConsoleOrgs();
  const org = list.status === "ok" ? await chooseOrg(list.orgs) : null;
  if (!org) redirect("/console/orgs");
  const query = new URLSearchParams(
    Object.entries(search).flatMap(([name, value]) =>
      [value ?? []].flat().map((one): [string, string] => [name, one]),
    ),
  ).toString();
  redirect(orgHref(org, query ? `${section}?${query}` : section));
}
