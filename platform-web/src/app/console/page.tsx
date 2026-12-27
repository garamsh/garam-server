import { redirect } from "next/navigation";

import { entryOrg } from "./_components/chosen-org";
import { listConsoleOrgs } from "./_components/console-orgs";
import { orgHref } from "./_components/navigation";

/**
 * `/console` is where the OAuth callback and the proxy send a signed-in
 * visitor. It opens their organization where it is known which, else
 * the list. It is a redirect on the server, so going back does not
 * return to it, and the list keeps its own address.
 */
export default async function ConsolePage() {
  const list = await listConsoleOrgs();
  const org = list.status === "ok" ? await entryOrg(list.orgs) : null;
  redirect(org ? orgHref(org, "") : "/console/orgs");
}
