"use client";

import { Button } from "@garam/design/ui/button";
import {
  deleteOperator,
  type DeleteOperatorState,
} from "@/features/orgs/actions";
import { useHydrated } from "@/hooks/use-hydrated";
import { useTranslator } from "@/lib/messages/locale-context";

import { ActionDialog } from "../../../../../../_components/action-dialog";

const initialState: DeleteOperatorState = { status: "idle" };

/**
 * Deletes one operator's registration, which stops that operator
 * authenticating to garam (ADR-0070). It ends a machine identity, so it
 * is slow on purpose: the person types the identifier, and the dialog
 * says what stops and what does not — nothing here reaches into the
 * cluster.
 */
export function DeleteOperatorForm({
  org,
  operator,
  name,
}: {
  org: string;
  operator: string;
  name: string;
}) {
  const hydrated = useHydrated();
  const t = useTranslator();

  return (
    <ActionDialog
      trigger={
        <Button variant="destructive" disabled={!hydrated}>
          {t("places.delete.label")}
        </Button>
      }
      title={t("places.delete.title", { name })}
      action={deleteOperator}
      initialState={initialState}
      fields={{ org, operator }}
      command={{
        label: t("places.delete.label"),
        consequence: t("places.delete.consequence"),
      }}
      confirmLabel={t("places.delete.label")}
      pendingLabel={t("places.delete.pending")}
      destructive
      typed={{ phrase: operator, mono: true }}
      done={(state) => state.status !== "error"}
    />
  );
}
