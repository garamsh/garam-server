"use client";

import { JsonDiff } from "@/components/json-diff";
import { Button } from "@garam/design/ui/button";
import type { IamPolicyKind } from "@/features/orgs";
import {
  rollbackPolicy,
  type RollbackPolicyState,
} from "@/features/orgs/actions";

import { ActionDialog } from "../../../../../_components/action-dialog";

import { useTranslator } from "@/lib/messages/locale-context";

import { useLaidOut } from "./policy-body";

const initialState: RollbackPolicyState = { status: "idle" };

/** What the chosen version changes of the default, both laid out. */
function Changes({
  org,
  kind,
  texts,
  labels,
}: {
  org: string;
  kind: IamPolicyKind;
  texts: [string, string];
  labels: [string, string];
}) {
  const t = useTranslator();
  const laid = useLaidOut(org, kind, texts);
  if (laid === null) {
    return (
      <p className="text-muted-foreground">{t("permissions.editor.reading")}</p>
    );
  }
  return (
    <JsonDiff
      before={laid[0]}
      after={laid[1]}
      beforeLabel={labels[0]}
      afterLabel={labels[1]}
    />
  );
}

/**
 * Makes one stored version the policy's default, from a dialog showing
 * what changes against the current one. An older one is a rollback and
 * says so. While the policy is active the change decides at once.
 */
export function MakeDefaultDialog({
  org,
  policy,
  kind,
  current,
  currentText,
  target,
  targetText,
  active,
}: {
  org: string;
  policy: string;
  kind: IamPolicyKind;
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
          <Changes
            org={org}
            kind={kind}
            texts={[currentText, targetText]}
            labels={[
              t("permissions.default.current", { version: current }),
              t("permissions.default.target", { version: target }),
            ]}
          />
        )
      }
    </ActionDialog>
  );
}
