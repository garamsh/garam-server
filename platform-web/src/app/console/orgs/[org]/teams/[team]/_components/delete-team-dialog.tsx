"use client";

import { Button } from "@garam/design/ui/button";
import { deleteGroup, type DeleteGroupState } from "@/features/orgs/actions";

import { ActionDialog } from "../../../../../_components/action-dialog";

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
  return (
    <ActionDialog
      trigger={
        <Button type="button" variant="destructive">
          Delete group
        </Button>
      }
      title={`Delete ${teamName}?`}
      description={<p>Removes its {memberships}. Its members stay.</p>}
      action={deleteGroup}
      initialState={initialState}
      fields={{ org, group: team }}
      command={{
        label: "Delete group",
        consequence:
          "Removes the group and its memberships, for good; its members stay.",
      }}
      confirmLabel="Delete group"
      pendingLabel="Deleting…"
      destructive
      done={(state) => state.status !== "error"}
    />
  );
}
