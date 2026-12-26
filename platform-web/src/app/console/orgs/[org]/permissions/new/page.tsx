import type { Metadata } from "next";

import { Banner } from "@garam/design/components/banner";
import { getOrg, readPolicyNames } from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

import { ApiUnreachable } from "../../../../_components/api-unreachable";
import { SettingsPage } from "../../../../_components/templates/settings-page";
import { creatableKinds } from "../_components/policy-actions";
import { CreatePolicyForm } from "./_components/create-policy-form";

/** Head metadata for the create route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("permissions.new.pageTitle") };
}

type Params = { params: Promise<{ org: string }> };

/**
 * Creates a guardrail or a permit and opens it as the draft it is
 * stored as (ADR-0173). The server is asked once, on the organization,
 * which kinds the caller may create, and only an explicit deny
 * withdraws one (ADR-0103); the policy service enforces the write
 * either way. A role is given to a team on the team's page instead
 * (ADR-0363), and the form says so.
 */
export default async function NewPolicyPage({ params }: Params) {
  const t = translator(await readLocale());
  const { org } = await params;
  const [offered, organization] = await Promise.all([
    creatableKinds(org),
    getOrg(org),
  ]);
  const names =
    organization.status === "ok" && offered.length > 0
      ? await readPolicyNames(org, organization.data)
      : null;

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
            ) : names === null ? (
              <ApiUnreachable subject={t("permissions.page.subject")} />
            ) : (
              <CreatePolicyForm org={org} offered={offered} names={names} />
            ),
        },
      ]}
    />
  );
}
