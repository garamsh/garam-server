"use client";

import { Button } from "@garam/design/ui/button";
import {
  revokeAgentSupervisor,
  withdrawAgentEnrollment,
  type RevokeAgentSupervisorState,
  type WithdrawAgentEnrollmentState,
} from "@/features/orgs/actions";

import { ActionDialog } from "../../../../_components/action-dialog";
import { InactiveButton } from "../../../../_components/inactive-button";

/**
 * Withdraws a join request after a dialog saying what ends. `denied` is
 * why the control is inactive, where the server denies
 * `iam:agent.enroll` (ADR-0113).
 */
export function WithdrawJoinRequest({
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
    return <InactiveButton reason={denied}>Withdraw</InactiveButton>;
  }
  return (
    <ActionDialog<WithdrawAgentEnrollmentState>
      trigger={
        <Button
          type="button"
          variant="outline"
          size="sm"
          aria-label={`Withdraw the approval for ${hostName}`}
        >
          Withdraw
        </Button>
      }
      title={`Withdraw the approval for ${hostName}?`}
      description={
        <p>
          The host can no longer enroll with it. Approving it again needs a
          fresh preparation on the host.
        </p>
      }
      action={withdrawAgentEnrollment}
      initialState={{ status: "idle" }}
      fields={{ org, enrollment }}
      confirmLabel="Withdraw approval"
      pendingLabel="Withdrawing…"
      destructive
      done={(state) => state.status === "done"}
    />
  );
}

/**
 * Revokes a PC's supervisor after a dialog saying what ends, inactive
 * with the reason where the server denies `iam:agent.enroll`.
 */
export function RevokeSupervisor({
  org,
  supervisor,
  hostName,
  agentName,
  denied,
}: {
  org: string;
  supervisor: string;
  hostName: string;
  agentName: string;
  denied: string | null;
}) {
  if (denied !== null) {
    return <InactiveButton reason={denied}>Revoke</InactiveButton>;
  }
  return (
    <ActionDialog<RevokeAgentSupervisorState>
      trigger={
        <Button
          type="button"
          variant="outline"
          size="sm"
          aria-label={`Revoke ${hostName}'s supervisor`}
        >
          Revoke
        </Button>
      }
      title={`Revoke ${hostName}'s supervisor?`}
      description={
        <p>
          {agentName} stops running on {hostName}: its activation and every
          unspent approval for it end now. The agent, its identity and its
          memory stay, and only a new approval stands a host up for it again.
        </p>
      }
      action={revokeAgentSupervisor}
      initialState={{ status: "idle" }}
      fields={{ org, supervisor }}
      confirmLabel="Revoke supervisor"
      pendingLabel="Revoking…"
      destructive
      done={(state) => state.status === "done"}
    />
  );
}
