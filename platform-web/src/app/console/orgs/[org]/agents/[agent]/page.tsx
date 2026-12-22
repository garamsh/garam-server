import { notFound, redirect } from "next/navigation";

import { isGrnSegment } from "@/lib/grn";

import { orgHref } from "../../../../_components/navigation";

type Params = {
  params: Promise<{ org: string; agent: string }>;
  searchParams?: Promise<{ tab?: string }>;
};

/**
 * A bot has no page of its own (ADR-0390): its address opens its
 * profile on Bots. The two tabs that changed it lead to the settings
 * screen, so a saved link still lands where it did.
 */
export default async function AgentPage({ params, searchParams }: Params) {
  const [{ org, agent }, query] = await Promise.all([params, searchParams]);
  // Not an identifier at all, a whole GRN say: no read takes it.
  if (!isGrnSegment(agent)) notFound();
  if (query?.tab === "settings") {
    redirect(orgHref(org, `agents/${agent}/settings`));
  }
  if (query?.tab === "plugins") {
    redirect(orgHref(org, `agents/${agent}/settings#plugins`));
  }
  redirect(orgHref(org, `agents?bot=${agent}`));
}
