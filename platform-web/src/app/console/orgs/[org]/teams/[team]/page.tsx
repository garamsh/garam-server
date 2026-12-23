import type { Metadata } from "next";

import { getGroup } from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

import TeamsPage from "../page";

/** Head metadata for a team's route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("teams.page.pageTitle") };
}

type Props = {
  params: Promise<{ org: string; team: string }>;
  searchParams: Promise<{ view?: string; kind?: string }>;
};

/** The Teams screen with one team open, which the address names. */
export default async function TeamPage(props: Props) {
  const { org, team } = await props.params;
  // A team that isn't there answers 404 (ADR-0011).
  await getGroup(org, team);
  return <TeamsPage {...props} />;
}
