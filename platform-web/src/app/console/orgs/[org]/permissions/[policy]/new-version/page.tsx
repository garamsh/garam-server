import type { Metadata } from "next";

import { getOrg } from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

import { ConsoleEditRule } from "../../../../../_components/permissions/screens";

/** Head metadata for this route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return {
    title: translator(await readLocale())("permissions.newVersion.pageTitle"),
  };
}

type Params = { params: Promise<{ org: string; policy: string }> };

/** Writes the next version of a rule (ADR-0173). */
export default async function EditRulePage({ params }: Params) {
  const { org, policy } = await params;
  await getOrg(org);
  return <ConsoleEditRule org={org} rule={decodeURIComponent(policy)} />;
}
