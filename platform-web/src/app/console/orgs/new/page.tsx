import type { Metadata } from "next";

import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

import { PageHeader } from "../../_components/page-header";
import { CreateOrgForm } from "./_components/create-org-form";

/** Head metadata for the create route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("orgs.new.pageTitle") };
}

/**
 * Hosts the create form; the work happens in the Server Action. The
 * form's one field is named by its label alone, under the page's title
 * and the one line saying what creating it makes the caller.
 */
export default async function NewOrgPage() {
  const t = translator(await readLocale());
  return (
    <div className="flex flex-col gap-6">
      <PageHeader
        title={t("orgs.new")}
        description={t("orgs.new.description")}
      />
      <CreateOrgForm />
    </div>
  );
}
