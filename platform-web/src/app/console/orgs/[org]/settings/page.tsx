import type { Metadata } from "next";

import {
  API_UNREACHABLE_TITLE,
  ApiUnreachableReason,
} from "@garam/design/components/api-unreachable";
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
export const metadata: Metadata = { title: "Settings — garam" };

type Params = { params: Promise<{ org: string }> };

const TITLE = "Settings";

/**
 * The organization's own settings: its name, the model routes its
 * clusters reported, the credentials its plugins are read with from each
 * registry, its trusted signers, and a danger zone that deletes it. The page asks the server once whether the caller may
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
        <PageHeader title={TITLE} />
        <Banner tone="warn" title={API_UNREACHABLE_TITLE}>
          <ApiUnreachableReason subject="this organization's settings" />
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
      title={TITLE}
      sections={[
        {
          id: "general",
          title: "General",
          content: (
            <div className="flex flex-col gap-4">
              <DescriptionList
                items={[
                  {
                    term: "Identifier",
                    description: <CopyId value={org} label={name} />,
                  },
                  ...(permissions.get("rename") === "denied"
                    ? [{ term: "Name", description: name }]
                    : []),
                ]}
              />
              {permissions.get("rename") !== "denied" && (
                <RenameOrgForm org={org} name={name} />
              )}
            </div>
          ),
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
                title: "Trusted signers",
                content:
                  trustPolicy.status === "ok" ? (
                    <TrustedSigners
                      org={org}
                      view={trustPolicy.data}
                      canWrite={permissions.get("rename") !== "denied"}
                    />
                  ) : (
                    <p className="text-muted-foreground">
                      garam could not read the trusted signers, or keeps none
                      here.
                    </p>
                  ),
              },
            ]),
      ]}
      after={
        permissions.get("delete") === "denied" ? undefined : (
          <DangerZone
            actions={[
              {
                title: "Delete this organization",
                control: <DeleteOrgDialog org={org} name={name} read={read} />,
              },
            ]}
          />
        )
      }
    />
  );
}
