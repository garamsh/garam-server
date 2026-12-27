import type { Metadata } from "next";

import { getOrg } from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

import { ConsoleTrial } from "../../../../_components/permissions/screens";

/** Head metadata for the trial route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("permissions.pageTitle") };
}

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
