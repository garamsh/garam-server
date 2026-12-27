import { redirect } from "next/navigation";

import { knownOrg } from "./_components/chosen-org";
import { listConsoleOrgs } from "./_components/console-orgs";
import { orgHref } from "./_components/navigation";

/**
 * `/console` is where the OAuth callback and the proxy send a signed-in
 * visitor. It opens the organization the caller means, and the list
 * where that is not known or the list was not read.
 */
export default async function ConsolePage() {
  const list = await listConsoleOrgs();
  const org = list.status === "ok" ? await knownOrg(list.orgs) : null;
  redirect(org === null ? "/console/orgs" : orgHref(org, ""));
}
