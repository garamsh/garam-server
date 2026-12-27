import type { Metadata } from "next";

import { getOrg } from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

import { ConsoleRules } from "../../../_components/permissions/screens";

/** Head metadata for the permissions route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("permissions.pageTitle") };
}

type Params = { params: Promise<{ org: string }> };

/**
 * The rules the organization is decided by (ADR-0169). The organization
 * is read for itself, so one the caller cannot read answers 404
 * (ADR-0011).
 */
export default async function PermissionsPage({ params }: Params) {
  const { org } = await params;
  await getOrg(org);
  return <ConsoleRules org={org} />;
}
