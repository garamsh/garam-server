"use client";

import { Button } from "@garam/design/ui/button";
import {
  deleteInstance,
  type DeleteInstanceState,
} from "@/features/orgs/actions";
import { useHydrated } from "@/hooks/use-hydrated";
import { useTranslator } from "@/lib/messages/locale-context";

import { ActionDialog } from "../../../../../../../_components/action-dialog";

const initialState: DeleteInstanceState = { status: "idle" };

/**
 * Deletes the organization's record of one instance, which stops it
 * authenticating to garam (ADR-0184 decision 7). Nothing in the instance
 * is touched: garam never dials it. The person types its identifier.
 */
export function DeleteInstanceForm({
  org,
  installation,
  instance,
  name,
}: {
  org: string;
  installation: string;
  instance: string;
  name: string;
}) {
  const hydrated = useHydrated();
  const t = useTranslator();

  return (
    <ActionDialog
      trigger={
        <Button variant="destructive" disabled={!hydrated}>
          {t("apps.delete.label")}
        </Button>
      }
      title={t("apps.delete.title", { name })}
      description={<p>{t("apps.delete.body")}</p>}
      action={deleteInstance}
      initialState={initialState}
      fields={{ org, installation, instance }}
      command={{
        label: t("apps.delete.label"),
        consequence: t("apps.delete.consequence"),
      }}
      confirmLabel={t("apps.delete.label")}
      pendingLabel={t("apps.delete.pending")}
      destructive
      typed={{ phrase: instance, mono: true }}
      done={(state) => state.status !== "error"}
    />
  );
}
