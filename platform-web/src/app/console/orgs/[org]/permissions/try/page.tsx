import { CONSOLE_METADATA } from "@/lib/console-metadata";
import { getOrg } from "@/features/orgs";

import { ConsoleTrial } from "../../../../_components/permissions/screens";

/** Head metadata for the trial route, in the request's language. */
export const metadata = CONSOLE_METADATA;

type Params = {
  params: Promise<{ org: string }>;
  searchParams: Promise<{ rule?: string }>;
};

/** What a draft would change, asked before it is put in use. */
export default async function TryPage({ params, searchParams }: Params) {
  const [{ org }, { rule }] = await Promise.all([params, searchParams]);
  await getOrg(org);
  return <ConsoleTrial org={org} rule={rule} />;
}
