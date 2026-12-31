import { CONSOLE_METADATA } from "@/lib/console-metadata";
import { getOrg } from "@/features/orgs";

import { ConsoleRule } from "../../../../_components/permissions/screens";

/** Head metadata for a rule's route, in the request's language. */
export const metadata = CONSOLE_METADATA;

type Params = { params: Promise<{ org: string; policy: string }> };

/** One rule and its versions. */
export default async function RulePage({ params }: Params) {
  const { org, policy } = await params;
  await getOrg(org);
  return <ConsoleRule org={org} rule={decodeURIComponent(policy)} />;
}
