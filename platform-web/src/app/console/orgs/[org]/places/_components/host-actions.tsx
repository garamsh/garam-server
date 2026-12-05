"use client";

import { Button } from "@garam/design/ui/button";
import {
  withdrawAgentEnrollment,
  type WithdrawAgentEnrollmentState,
} from "@/features/orgs/actions";

import { ActionDialog } from "../../../../_components/action-dialog";
import { InactiveButton } from "../../../../_components/inactive-button";

/**
 * Cancels a join request, which withdraws its approval, after a dialog saying what ends. `denied` is
 * why the control is inactive, where the server denies
 * `iam:agent.enroll` (ADR-0113).
 */
export function CancelJoinRequest({
  org,
  enrollment,
  hostName,
  denied,
}: {
  org: string;
  enrollment: string;
  hostName: string;
  denied: string | null;
}) {
  if (denied !== null) {
    return <InactiveButton reason={denied}>Cancel</InactiveButton>;
  }
  return (
    <ActionDialog<WithdrawAgentEnrollmentState>
      trigger={
        <Button
          type="button"
          variant="outline"
          size="sm"
          aria-label={`Cancel the join request from ${hostName}`}
        >
          Cancel
        </Button>
      }
      title={`Cancel the join request from ${hostName}?`}
      description={
        <p>
          {hostName} can no longer join with it. Letting it join again needs a
          fresh preparation on that PC.
        </p>
      }
      action={withdrawAgentEnrollment}
      initialState={{ status: "idle" }}
      fields={{ org, enrollment }}
      confirmLabel="Cancel join request"
      dismissLabel="Keep request"
      pendingLabel="Cancelling…"
      destructive
      done={(state) => state.status === "done"}
    />
  );
}
