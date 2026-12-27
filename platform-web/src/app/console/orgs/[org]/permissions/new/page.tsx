import type { Metadata } from "next";

import { Banner } from "@garam/design/components/banner";
import { creatableKinds, getOrg } from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

import { ConsoleNewRule } from "../../../../_components/permissions/screens";

/** Head metadata for the create route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("permissions.new.pageTitle") };
}

type Params = { params: Promise<{ org: string }> };

/**
 * Writes a new rule. The server is asked once, on the organization,
 * which kinds the caller may create, and only an explicit deny
 * withdraws one (ADR-0103, ADR-0173).
 */
export default async function NewRulePage({ params }: Params) {
  const t = translator(await readLocale());
  const { org } = await params;
  const [offered] = await Promise.all([creatableKinds(org), getOrg(org)]);
  if (offered.length === 0) {
    return <Banner tone="info" title={t("permissions.new.denied")} />;
  }
  return (
    <ConsoleNewRule
      org={org}
      mayAllow={offered.includes("permit")}
      mayBlock={offered.includes("guardrail")}
    />
  );
}
