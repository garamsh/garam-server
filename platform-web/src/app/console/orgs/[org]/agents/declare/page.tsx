import { redirect } from "next/navigation";

import { orgHref } from "../../../../_components/navigation";

type Params = { params: Promise<{ org: string }> };

/**
 * Where declaring a bot was its own page: a bot is made from New bot
 * alone now (ADR-0354), so a saved link lands there.
 */
export default async function DeclareBotPage({ params }: Params) {
  const { org } = await params;
  redirect(orgHref(org, "agents/new"));
}
