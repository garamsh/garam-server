import type { Metadata } from "next";

import { Banner } from "@garam/design/components/banner";
import { CopyId } from "@/components/copy-id";
import { DescriptionList } from "@/components/description-list";
import {
  getOrg,
  getOrgDeletionPreview,
  listModelRoutes,
  listPluginRegistryCredentials,
  readTrustPolicy,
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
import { ModelRoutes } from "./_components/model-routes";
import { PluginRegistries } from "./_components/plugin-registries";
import { RenameOrgForm } from "./_components/rename-org-form";
import { TrustedSigners } from "./_components/trusted-signers";

/** Head metadata for the settings route; Next.js reads it by name. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("settings.pageTitle") };
}

type Params = { params: Promise<{ org: string }> };

/**
 * The organization's own settings: its name under General, then one
 * folded Advanced section (ADR-0354) with its identifier, the model
 * routes its clusters reported, the credentials its plugins are read
 * with from each registry and its trusted signers, and a danger zone
 * that deletes it. The page asks the server once whether the caller may
 * rename and delete, and leaves a control out only on an explicit
 * deny; an unanswered check renders it and the API refuses (ADR-0103).
 *
 * What a deletion takes is read beside them, so the dialog can state
 * it before the act (ADR-0065).
 */
export default async function OrgSettingsPage({ params }: Params) {
  const { org } = await params;
  const [
    organization,
    permissions,
    preview,
    modelRoutes,
    registries,
    trustPolicy,
    locale,
  ] = await Promise.all([
    getOrg(org),
    checkPermissions(org, {
      rename: { action: "iam:org.update" },
      delete: { action: "iam:org.delete" },
    }),
    getOrgDeletionPreview(org),
    listModelRoutes(org),
    listPluginRegistryCredentials(org),
    readTrustPolicy(org),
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
              // The model routes the organization's clusters reported, by
              // name and state; a route and its key are registered on the
              // cluster, and garam takes no key (garam ADR-0341).
              ...(modelRoutes.status === "forbidden"
                ? []
                : [
                    {
                      id: "model-routes",
                      title: t("modelRoutes.title"),
                      content:
                        modelRoutes.status === "ok" ? (
                          <ModelRoutes routes={modelRoutes.data} t={t} />
                        ) : (
                          <p className="text-muted-foreground">
                            {t("modelRoutes.unread")}
                          </p>
                        ),
                    },
                  ]),
              // The credentials the organization's plugins are read with, by
              // registry (garam-server ADR 0335): set or removed, never read.
              // Setting one is `iam:org.update`, the rename check's action.
              ...(registries.status === "forbidden"
                ? []
                : [
                    {
                      id: "plugin-registries",
                      title: t("pluginRegistries.title"),
                      content:
                        registries.status === "ok" ? (
                          <PluginRegistries
                            org={org}
                            registries={registries.data}
                            canWrite={permissions.get("rename") !== "denied"}
                          />
                        ) : (
                          <p className="text-muted-foreground">
                            {t("pluginRegistries.unread")}
                          </p>
                        ),
                    },
                  ]),
              // The organization's trusted signers (garam-server#45), edited
              // only while some cluster lets garam write its TrustPolicy.
              ...(trustPolicy.status === "forbidden"
                ? []
                : [
                    {
                      id: "trusted-signers",
                      title: t("settings.signers.title"),
                      content:
                        trustPolicy.status === "ok" ? (
                          <TrustedSigners
                            org={org}
                            view={trustPolicy.data}
                            canWrite={permissions.get("rename") !== "denied"}
                          />
                        ) : (
                          <p className="text-muted-foreground">
                            {t("settings.signers.unread")}
                          </p>
                        ),
                    },
                  ]),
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
