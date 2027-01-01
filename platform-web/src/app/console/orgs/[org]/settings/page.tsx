import { Banner } from "@garam/design/components/banner";
import {
  getOrg,
  getOrgDeletionPreview,
  lookupBots,
  lookupOrgExports,
} from "@/features/orgs";
import { CONSOLE_METADATA } from "@/lib/console-metadata";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { checkPermissions } from "@/lib/permission-check";

import { PageHeader } from "../../../_components/page-header";
import { SettingsScreen } from "../../../_components/settings/screen";
import {
  DeleteOrgDialog,
  type DeletionPreviewRead,
} from "./_components/delete-org-dialog";
import { GeneralScreen } from "./_components/general-screen";

/** Head metadata for the settings route; Next.js reads it by name. */
export const metadata = CONSOLE_METADATA;

type Params = { params: Promise<{ org: string }> };

/**
 * The organization's General: its name and address, whether members may
 * hand tasks to their bots, where those bots may go, the way to its data
 * for an owner (garam ADR-0484), and deleting it (ADR-0405). The page asks the
 * server once whether the caller may rename and delete, and leaves a
 * control out only on an explicit deny; an unanswered check renders it
 * and the API refuses (ADR-0103).
 *
 * What a deletion takes is read beside them, so the dialog can state
 * it before the act (ADR-0065).
 */
export default async function OrgSettingsPage({ params }: Params) {
  const { org } = await params;
  const [organization, permissions, preview, exports, locale] =
    await Promise.all([
      getOrg(org),
      checkPermissions(org, {
        rename: { action: "iam:org.update" },
        delete: { action: "iam:org.delete" },
      }),
      getOrgDeletionPreview(org),
      lookupOrgExports(org),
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

  const { name, errands, botInternet, botHosts } = organization.data;
  // Counted only where the setting is drawn.
  const bots = botInternet ? await lookupBots(org) : undefined;
  const read: DeletionPreviewRead =
    preview.status === "ok"
      ? { status: "ok", preview: preview.data }
      : { status: preview.status };

  return (
    <SettingsScreen>
      <GeneralScreen
        org={org}
        name={name}
        mayRename={permissions.get("rename") !== "denied"}
        errands={errands}
        reach={
          botInternet && {
            internet: botInternet,
            hosts: botHosts ?? [],
            bots: bots?.status === "ok" ? bots.data.length : null,
          }
        }
        // Garam's own answer says who has the page, and a read it did not
        // answer hides none: the page says so itself.
        data={exports.status === "ok" || exports.status === "unreachable"}
        deletion={
          permissions.get("delete") !== "denied" && (
            <DeleteOrgDialog org={org} name={name} read={read} />
          )
        }
      />
    </SettingsScreen>
  );
}
