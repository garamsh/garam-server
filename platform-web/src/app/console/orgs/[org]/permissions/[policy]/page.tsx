import type { Metadata } from "next";

import { getOrg } from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

import { ConsoleRule } from "../../../../_components/permissions/screens";

/** Head metadata for a rule's route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return {
    title: translator(await readLocale())("permissions.page.pageTitle"),
  };
}

type Params = { params: Promise<{ org: string; policy: string }> };

/** One rule and its versions. */
export default async function RulePage({ params }: Params) {
  const { org, policy } = await params;
  await getOrg(org);
  return <ConsoleRule org={org} rule={decodeURIComponent(policy)} />;
}
