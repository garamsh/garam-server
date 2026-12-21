import type { Metadata } from "next";

import { Banner } from "@garam/design/components/banner";
import { CopyId } from "@/components/copy-id";
import { DescriptionList } from "@/components/description-list";
import {
  getOrg,
  getOrgDeletionPreview,
} from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { checkPermissions } from "@/lib/permission-check";

import { PageHeader } from "../../../_components/page-header";
import { AdvancedSection } from "../../../_components/templates/advanced-section";
import { DangerZone } from "../../../_components/templates/danger-zone";
import { SettingsPage } from "../../../_components/templates/settings-page";
import {
  DeleteOrgDialog,
  type DeletionPreviewRead,
} from "./_components/delete-org-dialog";
import { RenameOrgForm } from "./_components/rename-org-form";

/** Head metadata for the settings route; Next.js reads it by name. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("settings.pageTitle") };
}

type Params = { params: Promise<{ org: string }> };

/**
 * The organization's own settings: its name under General, its
 * identifier folded under Advanced (ADR-0354), and a danger zone that
 * deletes it. The model routes, plugin registries and trusted signers
 * are the clusters' and sit on the Clusters page. The page asks the
 * server once whether the caller may rename and delete, and leaves a
 * control out only on an explicit deny; an unanswered check renders it
 * and the API refuses (ADR-0103).
 *
 * What a deletion takes is read beside them, so the dialog can state
 * it before the act (ADR-0065).
 */
export default async function OrgSettingsPage({ params }: Params) {
  const { org } = await params;
  const [organization, permissions, preview, locale] = await Promise.all([
    getOrg(org),
    checkPermissions(org, {
      rename: { action: "iam:org.update" },
      delete: { action: "iam:org.delete" },
    }),
    getOrgDeletionPreview(org),
    readLocale(),
  ]);
  const t = translator(locale);

  if (organization.status === "unreachable") {
    return (
      <>
        <PageHeader title={t("settings.title")} />
        <Banner tone="warn" title={t("shared.apiUnreachableTitle")}>
          {t("shared.apiUnreachableBody", { subject: t("settings.subject") })}
        </Banner>
      </>
    );
  }

  const { name } = organization.data;
  const read: DeletionPreviewRead =
    preview.status === "ok"
      ? { status: "ok", preview: preview.data }
      : { status: preview.status };

  return (
    <SettingsPage
      title={t("settings.title")}
      sections={[
        {
          id: "general",
          title: t("settings.general"),
          content: (
            <div className="flex flex-col gap-4">
              {permissions.get("rename") === "denied" ? (
                <DescriptionList
                  items={[{ term: t("settings.nameTerm"), description: name }]}
                />
              ) : (
                <RenameOrgForm org={org} name={name} />
              )}
            </div>
          ),
        },
      ]}
      after={
        <>
          <AdvancedSection
            title={t("settings.advanced")}
            parts={[
              {
                id: "identifier",
                title: t("settings.identifier"),
                content: <CopyId value={org} label={name} />,
              },
            ]}
          />
          {permissions.get("delete") !== "denied" && (
            <DangerZone
              actions={[
                {
                  title: t("settings.deleteThis"),
                  control: (
                    <DeleteOrgDialog org={org} name={name} read={read} />
                  ),
                },
              ]}
            />
          )}
        </>
      }
    />
  );
}
