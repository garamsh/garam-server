"use client";

import { JsonDiff } from "@/components/json-diff";
import { Button } from "@garam/design/ui/button";
import {
  rollbackPolicy,
  type RollbackPolicyState,
} from "@/features/orgs/actions";

import { ActionDialog } from "../../../../../_components/action-dialog";

import { useTranslator } from "@/lib/messages/locale-context";

const initialState: RollbackPolicyState = { status: "idle" };

/**
 * Makes one stored version the policy's default, from a dialog showing
 * what changes against the current one. An older one is a rollback and
 * says so. While the policy is active the change decides at once.
 */
export function MakeDefaultDialog({
  org,
  policy,
  current,
  currentText,
  target,
  targetText,
  active,
}: {
  org: string;
  policy: string;
  current: number;
  /** The default version's text, or null where it holds none. */
  currentText: string | null;
  target: number;
  /** The chosen version's text, or null where it holds none. */
  targetText: string | null;
  active: boolean;
}) {
  const t = useTranslator();
  const rollback = target < current;
  const action = t(
    rollback ? "permissions.default.rollback" : "permissions.default.make",
    { target },
  );
  return (
    <ActionDialog
      trigger={
        <Button type="button" variant="outline" size="sm">
          {action}
        </Button>
      }
      title={t(
        rollback
          ? "permissions.default.rollbackTitle"
          : "permissions.default.makeTitle",
        { target },
      )}
      description={
        <p>
          {active
            ? t("permissions.default.active", { target })
            : t("permissions.default.inactive")}
        </p>
      }
      action={rollbackPolicy}
      initialState={initialState}
      fields={{ org, policy, version: target }}
      confirmLabel={action}
      pendingLabel={t("permissions.default.pending")}
      done={(state) => state.status === "idle"}
      outcome={() =>
        rollback
          ? t("permissions.default.rolledBack", { target })
          : t("permissions.default.made", { target })
      }
      area="versions"
    >
      {() =>
        currentText !== null &&
        targetText !== null && (
          <JsonDiff
            before={currentText}
            after={targetText}
            beforeLabel={t("permissions.default.current", { version: current })}
            afterLabel={t("permissions.default.target", { version: target })}
          />
        )
      }
    </ActionDialog>
  );
}
