"use client";

import { useRouter } from "next/navigation";

import { Banner } from "@garam/design/components/banner";
import { SettingsButton } from "@garam/design/settings/frame.tsx";
import type { OrgDeletionPreview } from "@/features/orgs";
import { deleteOrg, type DeleteOrgState } from "@/features/orgs/actions";
import { useHydrated } from "@/hooks/use-hydrated";
import { useTranslator } from "@/lib/messages/locale-context";

import { ActionDialog } from "../../../../_components/action-dialog";

const initialState: DeleteOrgState = { status: "idle" };

type Counts = OrgDeletionPreview["counts"];

/** What each counted kind is called, in the console's own words. */
const KINDS = [
  "documents",
  "files",
  "members",
  "groups",
  "projects",
  "bots",
  "operators",
  "installations",
  "instances",
  "policies",
  "invitations",
] as const satisfies readonly (keyof Counts)[];

/**
 * What the dialog was handed of the preview: garam's answer, or why
 * there is none. Without one the dialog has no confirm field, so the
 * delete cannot be confirmed: the act is confirmed against what it
 * destroys (ADR-0103 §Patterns).
 */
export type DeletionPreviewRead =
  | { status: "ok"; preview: OrgDeletionPreview }
  | { status: "forbidden" }
  | { status: "unreachable" };

/**
 * Deletes the organization, which nothing undoes. It is slow on
 * purpose: the dialog lists what garam counted the deletion takes
 * (ADR-0065), and the person types the organization's name.
 */
export function DeleteOrgDialog({
  org,
  name,
  read,
}: {
  org: string;
  name: string;
  read: DeletionPreviewRead;
}) {
  const t = useTranslator();
  const hydrated = useHydrated();
  const router = useRouter();
  return (
    <ActionDialog
      trigger={
        <SettingsButton
          aria-label={t("settings.delete.button")}
          disabled={!hydrated}
        >
          {t("settings.delete.short")}
        </SettingsButton>
      }
      title={t("settings.delete.title", { name })}
      action={deleteOrg}
      initialState={initialState}
      fields={{
        org,
        confirmation: read.status === "ok" ? read.preview.confirmation : "",
      }}
      command={{
        label: t("settings.delete.button"),
        consequence: t("settings.delete.consequence"),
      }}
      confirmLabel={t("settings.delete.button")}
      pendingLabel={t("settings.delete.pending")}
      destructive
      typed={{ phrase: name }}
      blocked={read.status !== "ok"}
      done={(state) => state.status !== "error"}
      // Opening reads the preview again, so a page left open does not
      // confirm the deletion against what it held when it loaded.
      onOpen={() => router.refresh()}
    >
      {() => <DeletionPreview read={read} />}
    </ActionDialog>
  );
}

/** What garam counted the deletion takes, or why it did not say. */
function DeletionPreview({ read }: { read: DeletionPreviewRead }) {
  const t = useTranslator();
  if (read.status !== "ok") {
    return (
      <Banner tone="info" title={t("settings.delete.unknown")}>
        {read.status === "forbidden"
          ? t("settings.delete.forbidden")
          : t("settings.delete.unreachable")}
      </Banner>
    );
  }
  return <DeletionList preview={read.preview} />;
}

/**
 * What goes with the organization and what stays after it: the kinds it
 * holds by count, a zero left out, and what reaches past it.
 */
function DeletionList({ preview }: { preview: OrgDeletionPreview }) {
  const t = useTranslator();
  const { counts, apps, clusters, ordersKept } = preview;
  const held = KINDS.filter((kind) => (counts[kind] ?? 0) > 0);
  const told = clusters.filter((cluster) => cluster.reachable);
  const silent = clusters.filter((cluster) => !cluster.reachable);
  const leaving = apps.filter((app) => app.botsLeft > 0);
  const goes = held.length + apps.length + told.length > 0;
  const stays = ordersKept > 0 || silent.length > 0 || leaving.length > 0;
  return (
    <div className="flex flex-col gap-4">
      {goes ? (
        <Goes counts={counts} held={held} apps={apps} clusters={told} />
      ) : (
        <p>{t("settings.delete.nothing")}</p>
      )}
      {stays && (
        <div className="flex flex-col gap-2">
          <p>{t("settings.delete.keeps")}</p>
          <ul className="flex flex-col gap-1">
            {ordersKept > 0 && (
              <li>{t("settings.delete.orders", { n: ordersKept })}</li>
            )}
            {silent.map((cluster) => (
              <li key={cluster.name} className="wrap-anywhere">
                {t("settings.delete.clusterKept", {
                  name: cluster.name,
                  n: cluster.bots,
                })}
              </li>
            ))}
            {leaving.map((app) => (
              <li key={app.name} className="wrap-anywhere">
                {t("settings.delete.appBotsKept", {
                  name: app.name,
                  n: app.botsLeft,
                })}
              </li>
            ))}
          </ul>
        </div>
      )}
    </div>
  );
}

function Goes({
  counts,
  held,
  apps,
  clusters,
}: Pick<OrgDeletionPreview, "counts" | "apps" | "clusters"> & {
  held: readonly (typeof KINDS)[number][];
}) {
  const t = useTranslator();
  return (
    <div className="flex flex-col gap-2">
      <p>{t("settings.delete.takes")}</p>
      <ul className="flex flex-col gap-1">
        {held.map((kind) => (
          <li key={kind} className="flex items-baseline gap-2">
            <span className="min-w-6 text-right font-mono tabular-nums">
              {counts[kind]}
            </span>
            <span>
              {t(
                `settings.kind.${kind}.${counts[kind] === 1 ? "one" : "many"}`,
              )}
            </span>
          </li>
        ))}
        {apps.map((app) => (
          <li key={app.name} className="wrap-anywhere">
            {t("settings.delete.app", {
              name: app.name,
              n: app.organizations,
            })}
          </li>
        ))}
        {clusters.map((cluster) => (
          <li key={cluster.name} className="wrap-anywhere">
            {t("settings.delete.cluster", {
              name: cluster.name,
              n: cluster.bots,
            })}
          </li>
        ))}
      </ul>
    </div>
  );
}
