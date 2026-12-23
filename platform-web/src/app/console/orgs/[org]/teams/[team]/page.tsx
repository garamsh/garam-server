import type { Metadata } from "next";

import { getGroup } from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

/** Head metadata for a team's route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("teams.page.pageTitle") };
}

type Props = { params: Promise<{ org: string; team: string }> };

/**
 * One team open on the Teams screen, which the layout draws: nothing,
 * unless the team isn't there, which answers 404 (ADR-0011).
 */
export default async function TeamPage({ params }: Props) {
  const { org, team } = await params;
  await getGroup(org, team);
  return null;
}
