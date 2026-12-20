"use client";

import { Button } from "@garam/design/ui/button";
import { deleteGroup, type DeleteGroupState } from "@/features/orgs/actions";

import { ActionDialog } from "../../../../../_components/action-dialog";

import { useTranslator } from "@/lib/messages/locale-context";

const initialState: DeleteGroupState = { status: "idle" };

/**
 * Deletes the team after a dialog naming it and what goes with it.
 * garam brings a deleted team back by no route, so one click is not
 * enough. A deleted team opens the list.
 */
export function DeleteTeamDialog({
  org,
  team,
  teamName,
  memberships,
}: {
  org: string;
  team: string;
  teamName: string;
  /** How many memberships go with it, as a phrase. */
  memberships: string;
}) {
  const t = useTranslator();
  return (
    <ActionDialog
      trigger={
        <Button type="button" variant="destructive">
          {t("teams.delete")}
        </Button>
      }
      title={t("teams.delete.title", { name: teamName })}
      description={<p>{t("teams.delete.body", { memberships })}</p>}
      action={deleteGroup}
      initialState={initialState}
      fields={{ org, group: team }}
      command={{
        label: t("teams.delete"),
        consequence: t("teams.delete.consequence"),
      }}
      confirmLabel={t("teams.delete")}
      pendingLabel={t("teams.delete.pending")}
      destructive
      done={(state) => state.status !== "error"}
    />
  );
}
