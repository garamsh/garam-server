import type { Metadata } from "next";

import { getOrg } from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

import PeoplePage from "../people/page";
import AgentsPage from "../agents/page";

/** Head metadata for the teams route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("teams.pageTitle") };
}

type Props = {
  params: Promise<{ org: string }>;
  searchParams: Promise<{ view?: string; kind?: string }>;
};

/**
 * The organization's teams (garam ADR-0398), with the lists of its
 * people and of its bots beside them; the layout draws the teams, and
 * this gives the list shown in their place. The organization is read
 * for itself, so one the caller cannot read answers 404 (ADR-0011).
 */
export default async function TeamsPage({ params, searchParams }: Props) {
  const [{ org }, query] = await Promise.all([params, searchParams]);
  await getOrg(org);
  const kind = query.view === "list" ? query.kind : undefined;
  return (
    <>
      {kind === "person" && (
        <PeoplePage
          params={params}
          searchParams={Promise.resolve({ kind: "people", embedded: true })}
        />
      )}
      {kind === "bot" && (
        <AgentsPage params={params} searchParams={Promise.resolve({})} />
      )}
    </>
  );
}
