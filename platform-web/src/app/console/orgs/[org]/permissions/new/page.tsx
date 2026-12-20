import type { Metadata } from "next";

import { Banner } from "@garam/design/components/banner";
import {
  lookupAgents,
  lookupBots,
  lookupGroups,
  lookupOrgMembers,
  lookupProjects,
  roleLinkChoices,
  type RefusableRead,
} from "@/features/orgs";
import { formatGrn } from "@/lib/grn";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

import { SettingsPage } from "../../../../_components/templates/settings-page";
import { creatableKinds } from "../_components/policy-actions";
import { CreatePolicyForm } from "./_components/create-policy-form";

/** Head metadata for the create route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("permissions.new.pageTitle") };
}

type Params = { params: Promise<{ org: string }> };

/** What a read holds, or null where it was refused or not read. */
function held<T>(read: RefusableRead<T>): T | null {
  return read.status === "ok" ? read.data : null;
}

/**
 * Creates a role link, a guardrail or a permit and opens it as the
 * draft it is stored as (ADR-0173). The server is asked once, on the
 * organization, which kinds the caller may create, and only an
 * explicit deny withdraws one (ADR-0103); the policy service enforces
 * the write either way. The role form's choices are read from the
 * organization's groups, agents, bots, people and projects.
 */
export default async function NewPolicyPage({ params }: Params) {
  const t = translator(await readLocale());
  const { org } = await params;
  const [offered, teams, agents, bots, members, projects] = await Promise.all([
    creatableKinds(org),
    lookupGroups(org),
    lookupAgents(org),
    lookupBots(org),
    lookupOrgMembers(org),
    lookupProjects(org),
  ]);

  return (
    <SettingsPage
      title={t("permissions.new.title")}
      description={t("permissions.new.description")}
      sections={[
        {
          id: "policy",
          title: t("permissions.new.section"),
          content:
            offered.length === 0 ? (
              <Banner tone="info" title={t("permissions.new.denied")} />
            ) : (
              <CreatePolicyForm
                org={org}
                orgGrn={formatGrn("root", "iam", "org", org)}
                offered={offered}
                choices={roleLinkChoices(
                  {
                    teams: held(teams),
                    agents: held(agents),
                    bots: held(bots),
                    members: held(members),
                    projects: held(projects),
                  },
                  t,
                )}
              />
            ),
        },
      ]}
    />
  );
}
