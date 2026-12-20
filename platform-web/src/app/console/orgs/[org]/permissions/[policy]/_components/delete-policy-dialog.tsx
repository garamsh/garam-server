"use client";

import { Button } from "@garam/design/ui/button";
import { deletePolicy, type DeletePolicyState } from "@/features/orgs/actions";

import { ActionDialog } from "../../../../../_components/action-dialog";

import { useTranslator } from "@/lib/messages/locale-context";

const initialState: DeletePolicyState = { status: "idle" };

/**
 * Deletes the policy once its name is typed. Its versions go with it
 * and garam brings none back, so one click is not enough. A deleted
 * policy opens the list.
 */
export function DeletePolicyDialog({
  org,
  policy,
  policyName,
}: {
  org: string;
  policy: string;
  policyName: string;
}) {
  const t = useTranslator();
  return (
    <ActionDialog
      trigger={
        <Button type="button" variant="destructive">
          {t("permissions.delete")}
        </Button>
      }
      title={t("permissions.delete.title", { name: policyName })}
      description={<p>{t("permissions.delete.body")}</p>}
      action={deletePolicy}
      initialState={initialState}
      fields={{ org, policy }}
      typed={{ phrase: policyName }}
      command={{
        label: t("permissions.delete"),
        consequence: t("permissions.delete.consequence"),
      }}
      confirmLabel={t("permissions.delete")}
      pendingLabel={t("permissions.delete.pending")}
      destructive
      done={(state) => state.status !== "error"}
    />
  );
}
