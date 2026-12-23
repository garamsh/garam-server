import type { Metadata } from "next";

import { getOrg, lookupGroups } from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

import { ApiUnreachable } from "../../../_components/api-unreachable";
import { RefusedRead } from "../../../_components/refused-read";
import PeoplePage from "../people/page";
import AgentsPage from "../agents/page";
import { TeamScreen } from "./_components/team-screen";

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
 * people and of its bots beside them. The organization is read for
 * itself, so one the caller cannot read answers 404 (ADR-0011).
 */
export default async function TeamsPage({ params, searchParams }: Props) {
  const t = translator(await readLocale());
  const [{ org }, query] = await Promise.all([params, searchParams]);
  const [organization, teams] = await Promise.all([
    getOrg(org),
    lookupGroups(org),
  ]);
  if (organization.status === "unreachable") {
    return <ApiUnreachable subject={t("teams.subject")} />;
  }
  if (teams.status === "forbidden") {
    return <RefusedRead subject={t("teams.subject")} />;
  }
  const kind = query.view === "list" ? query.kind : undefined;
  return (
    <TeamScreen org={org}>
      {kind === "person" && (
        <PeoplePage
          params={params}
          searchParams={Promise.resolve({ kind: "people", embedded: true })}
        />
      )}
      {kind === "bot" && (
        <AgentsPage params={params} searchParams={Promise.resolve({})} />
      )}
    </TeamScreen>
  );
}
