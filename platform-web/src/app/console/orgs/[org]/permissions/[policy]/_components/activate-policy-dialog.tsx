"use client";

import { Button } from "@garam/design/ui/button";
import {
  activatePolicy,
  type ActivatePolicyState,
} from "@/features/orgs/actions";

import { ActionDialog } from "../../../../../_components/action-dialog";

import { useTranslator } from "@/lib/messages/locale-context";

const initialState: ActivatePolicyState = { status: "idle" };

/**
 * Activates a draft policy from a dialog stating the version it will
 * decide by. The policy service refuses a caller who may not, and its
 * answer stays in the dialog.
 */
export function ActivatePolicyDialog({
  org,
  policy,
  policyName,
  version,
}: {
  org: string;
  policy: string;
  policyName: string;
  version: number;
}) {
  const t = useTranslator();
  return (
    <ActionDialog
      trigger={<Button type="button">{t("permissions.activate")}</Button>}
      title={t("permissions.activate.title", { name: policyName })}
      description={<p>{t("permissions.activate.body", { version })}</p>}
      action={activatePolicy}
      initialState={initialState}
      fields={{ org, policy }}
      command={{
        label: t("permissions.activate.command"),
        consequence: t("permissions.activate.consequence", { version }),
      }}
      confirmLabel={t("permissions.activate.command")}
      pendingLabel={t("permissions.activate.pending")}
      done={(state) => state.status === "idle"}
      outcome={() => t("permissions.activate.outcome", { version })}
      area="lifecycle"
    />
  );
}
