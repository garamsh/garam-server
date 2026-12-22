"use client";

import { Button } from "@garam/design/ui/button";
import { uninstallApp, type UninstallAppState } from "@/features/orgs/actions";
import { useHydrated } from "@/hooks/use-hydrated";
import { useTranslator } from "@/lib/messages/locale-context";

import { ActionDialog } from "../../../../../../_components/action-dialog";

const initialState: UninstallAppState = { status: "idle" };

/**
 * Uninstalls one app, which nothing undoes (ADR-0192 decision 4): its
 * instances, their keys and tokens, and every policy that names the
 * installation or an instance go with it, and installing it again
 * inherits none of them. The person types the app's slug, and the
 * dialog says what goes and what does not: nothing in the instances
 * themselves is touched.
 */
export function UninstallForm({
  org,
  installation,
  name,
}: {
  org: string;
  installation: string;
  name: string;
}) {
  const hydrated = useHydrated();
  const t = useTranslator();

  return (
    <ActionDialog
      trigger={
        <Button variant="destructive" disabled={!hydrated}>
          {t("apps.uninstall.label")}
        </Button>
      }
      title={t("apps.uninstall.title", { name })}
      description={
        <>
          <p>{t("apps.uninstall.deletes")}</p>
          <p>{t("apps.uninstall.again", { name })}</p>
        </>
      }
      action={uninstallApp}
      initialState={initialState}
      fields={{ org, installation }}
      command={{
        label: t("apps.uninstall.label"),
        consequence: t("apps.uninstall.consequence"),
      }}
      confirmLabel={t("apps.uninstall.label")}
      pendingLabel={t("apps.uninstall.pending")}
      destructive
      typed={{ phrase: installation, mono: true }}
      done={(state) => state.status !== "error"}
    />
  );
}
