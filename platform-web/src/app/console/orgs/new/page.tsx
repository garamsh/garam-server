import type { Metadata } from "next";

import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

import { SettingsPage } from "../../_components/templates/settings-page";
import { CreateOrgForm } from "./_components/create-org-form";

/** Head metadata for the create route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("orgs.new.pageTitle") };
}

/** Hosts the create form; the work happens in the Server Action. */
export default async function NewOrgPage() {
  const t = translator(await readLocale());
  return (
    <SettingsPage
      title={t("orgs.new")}
      description={t("orgs.new.description")}
      sections={[
        {
          id: "organization",
          title: t("orgs.new.section"),
          content: <CreateOrgForm />,
        },
      ]}
    />
  );
}
