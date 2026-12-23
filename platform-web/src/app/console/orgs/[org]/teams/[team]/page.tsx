import type { Metadata } from "next";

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
export default function TeamPage(props: Props) {
  return <TeamsPage {...props} />;
}
