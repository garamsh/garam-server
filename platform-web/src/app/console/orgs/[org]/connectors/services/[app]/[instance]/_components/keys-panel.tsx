"use client";

import { KeyRound } from "lucide-react";
import { useState } from "react";

import { DataTable, type ColumnDef } from "@/components/data-table";
import { StatusDot } from "@/components/status-dot";
import { Time } from "@/components/time";
import { Button } from "@garam/design/ui/button";
import type { InstanceKey } from "@/features/orgs";
import {
  revokeInstanceKey,
  type RevokeInstanceKeyState,
} from "@/features/orgs/actions";
import { useHydrated } from "@/hooks/use-hydrated";
import { withSlot } from "@/lib/messages/slot";
import { useTranslator } from "@/lib/messages/locale-context";

import { ActionDialog } from "../../../../../../../_components/action-dialog";
import { EmptyState } from "../../../../../../../_components/empty-state";
import { CopyableCode } from "../../../../clusters/_components/copyable-code";
import { KEY_STATUS } from "../../../_components/app-labels";

const initialState: RevokeInstanceKeyState = { status: "idle" };

/** Withdraws one key, after saying what stops working. */
function RevokeKey({
  org,
  installation,
  instance,
  kid,
}: {
  org: string;
  installation: string;
  instance: string;
  kid: string;
}) {
  const hydrated = useHydrated();
  const t = useTranslator();
  const [revoked, setRevoked] = useState(false);
  if (revoked) {
    return (
      <span role="status" className="text-muted-foreground">
        {t("apps.keys.revoked")}
      </span>
    );
  }
  return (
    <div className="flex justify-end">
      <ActionDialog
        trigger={
          <Button variant="ghost" size="sm" disabled={!hydrated}>
            {t("apps.keys.revoke")}
          </Button>
        }
        title={t("apps.keys.revokeTitle")}
        description={<p>{t("apps.keys.revokeBody")}</p>}
        action={revokeInstanceKey}
        initialState={initialState}
        fields={{ org, installation, instance, kid }}
        confirmLabel={t("apps.keys.revokeConfirm")}
        pendingLabel={t("apps.keys.revoking")}
        destructive
        done={(state) => state.status === "revoked"}
        onAnswer={(state) => setRevoked(state.status === "revoked")}
      />
    </div>
  );
}

/**
 * Every key the instance registered, withdrawn ones included, with
 * where each stands (ADR-0184 decision 7). A key is `retiring` until
 * the moment garam stops accepting it, which the row says. Revoking is
 * here; `canRevoke` is false only where the server denied it.
 */
export function KeysPanel({
  org,
  installation,
  instance,
  keys,
  canRevoke,
}: {
  org: string;
  installation: string;
  instance: string;
  keys: InstanceKey[];
  canRevoke: boolean;
}) {
  const t = useTranslator();
  const columns: ColumnDef<InstanceKey, unknown>[] = [
    {
      accessorKey: "kid",
      header: t("apps.keys.fingerprint"),
      enableSorting: false,
      cell: ({ row }) => (
        <CopyableCode
          value={row.original.kid}
          shown={`${row.original.kid.slice(0, 12)}…`}
          label={t("apps.keys.fingerprintLabel")}
        />
      ),
    },
    {
      accessorKey: "state",
      header: t("apps.keys.state"),
      cell: ({ row }) => {
        const key = row.original;
        return (
          <span className="flex flex-wrap items-center gap-x-1.5">
            <StatusDot
              tone={KEY_STATUS[key.state].tone}
              label={t(KEY_STATUS[key.state].label)}
            />
            {key.state === "retiring" && key.retiresAt && (
              <span className="text-muted-foreground">
                {withSlot(
                  t("apps.keys.until", { when: "{when}" }),
                  "when",
                  <Time value={key.retiresAt} />,
                )}
              </span>
            )}
            {key.state === "revoked" && key.revokedAt && (
              <span className="text-muted-foreground">
                <Time value={key.revokedAt} />
              </span>
            )}
          </span>
        );
      },
    },
    {
      accessorKey: "createdAt",
      header: t("apps.keys.registered"),
      cell: ({ row }) => <Time value={row.original.createdAt} />,
    },
    {
      id: "actions",
      header: () => <span className="sr-only">{t("apps.keys.actions")}</span>,
      enableSorting: false,
      cell: ({ row }) =>
        canRevoke && row.original.state !== "revoked" ? (
          <RevokeKey
            org={org}
            installation={installation}
            instance={instance}
            kid={row.original.kid}
          />
        ) : null,
    },
  ];

  return (
    <DataTable
      label={t("apps.keys.table")}
      columns={columns}
      data={keys}
      getRowId={(key) => key.kid}
      empty={<EmptyState icon={KeyRound} title={t("apps.keys.empty")} />}
    />
  );
}
