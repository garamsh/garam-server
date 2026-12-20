import type { Metadata } from "next";

import { Banner } from "@garam/design/components/banner";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { checkPermissions } from "@/lib/permission-check";

import { SettingsPage } from "../../../../_components/templates/settings-page";
import { CreateTeamForm } from "./_components/create-team-form";

/** Head metadata for the create-team route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("teams.new.pageTitle") };
}

type Params = { params: Promise<{ org: string }> };

/**
 * Creates a team and opens it. Members are added on the team's own
 * page, where the people and agents they can be chosen from are read.
 * A caller the server answers may not create one is told so in place
 * of a form it would refuse; any other answer renders the form.
 */
export default async function NewTeamPage({ params }: Params) {
  const t = translator(await readLocale());
  const { org } = await params;
  const permissions = await checkPermissions(org, {
    create: { action: "iam:group.create" },
  });

  return (
    <SettingsPage
      title={t("teams.new.title")}
      description={t("teams.new.description")}
      sections={[
        {
          id: "name",
          title: t("teams.new.section"),
          content:
            permissions.get("create") === "denied" ? (
              <Banner tone="info" title={t("teams.new.denied")} />
            ) : (
              <CreateTeamForm org={org} />
            ),
        },
      ]}
    />
  );
}
