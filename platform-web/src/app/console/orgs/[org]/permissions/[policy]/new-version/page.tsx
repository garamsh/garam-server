import { CONSOLE_METADATA } from "@/lib/console-metadata";
import { getOrg } from "@/features/orgs";

import { ConsoleEditRule } from "../../../../../_components/permissions/screens";

/** Head metadata for this route, in the request's language. */
export const metadata = CONSOLE_METADATA;

type Params = { params: Promise<{ org: string; policy: string }> };

/** Writes the next version of a rule (ADR-0173). */
export default async function EditRulePage({ params }: Params) {
  const { org, policy } = await params;
  await getOrg(org);
  return <ConsoleEditRule org={org} rule={decodeURIComponent(policy)} />;
}
