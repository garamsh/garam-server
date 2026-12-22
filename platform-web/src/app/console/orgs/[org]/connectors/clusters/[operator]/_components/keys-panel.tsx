"use client";

import { KeyRound, RefreshCw } from "lucide-react";
import Link from "next/link";
import { useState } from "react";

import { DataTable, type ColumnDef } from "@/components/data-table";
import { StatusDot } from "@/components/status-dot";
import { Time } from "@/components/time";
import { Button } from "@garam/design/ui/button";
import {
  revokeOperatorKey,
  type RevokeOperatorKeyState,
} from "@/features/orgs/actions";
import type { OperatorKey } from "@/features/orgs";
import { useHydrated } from "@/hooks/use-hydrated";
import { useTranslator } from "@/lib/messages/locale-context";
import { withSlot } from "@/lib/messages/slot";

import { ActionDialog } from "../../../../../../_components/action-dialog";
import { EmptyState } from "../../../../../../_components/empty-state";
import { CopyableCode } from "../../_components/copyable-code";
import {
  KEY_STATUS,
  MAX_LIVE_KEYS,
  liveKeys,
} from "../../_components/operator-status";

const initialState: RevokeOperatorKeyState = { status: "idle" };

/**
 * A key's fingerprint, shortened for the table and copyable whole. It is
 * what an assertion names the key by, so it is what a person compares
 * against the key installed in the cluster.
 */
function Fingerprint({ kid }: { kid: string }) {
  const t = useTranslator();
  return (
    <CopyableCode
      value={kid}
      shown={`${kid.slice(0, 12)}…`}
      label={t("places.keys.fingerprintLabel")}
    />
  );
}

/** Withdraws one key, after saying what stops working. */
function RevokeKey({
  org,
  operator,
  kid,
}: {
  org: string;
  operator: string;
  kid: string;
}) {
  const hydrated = useHydrated();
  const t = useTranslator();
  const [revoked, setRevoked] = useState(false);
  if (revoked) {
    return (
      <span role="status" className="text-muted-foreground">
        {t("places.keys.revoked")}
      </span>
    );
  }
  return (
    <div className="flex justify-end">
      <ActionDialog
        trigger={
          <Button variant="ghost" size="sm" disabled={!hydrated}>
            {t("places.keys.revoke")}
          </Button>
        }
        title={t("places.keys.revokeTitle")}
        description={<p>{t("places.keys.revokeBody")}</p>}
        action={revokeOperatorKey}
        initialState={initialState}
        fields={{ org, operator, kid }}
        confirmLabel={t("places.keys.revokeConfirm")}
        pendingLabel={t("places.keys.revoking")}
        destructive
        done={(state) => state.status === "revoked"}
        onAnswer={(state) => setRevoked(state.status === "revoked")}
      />
    </div>
  );
}

/**
 * Every key the operator was issued, withdrawn ones included, with where
 * each stands and when it last obtained a token (ADR-0102). Issuing the
 * first key and rotating are the operator's setup page; revoking is
 * here. `canIssue` and `canRevoke` are false only where the server
 * denied the action.
 */
export function KeysPanel({
  org,
  operator,
  keys,
  setupHref,
  canIssue,
  canRevoke,
}: {
  org: string;
  operator: string;
  keys: OperatorKey[];
  setupHref: string;
  canIssue: boolean;
  canRevoke: boolean;
}) {
  const t = useTranslator();
  const live = liveKeys(keys);
  const columns: ColumnDef<OperatorKey, unknown>[] = [
    {
      accessorKey: "kid",
      header: t("places.keys.fingerprint"),
      enableSorting: false,
      cell: ({ row }) => <Fingerprint kid={row.original.kid} />,
    },
    {
      accessorKey: "state",
      header: t("places.keys.state"),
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
                  t("places.keys.until", { when: "{when}" }),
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
      accessorKey: "issuedAt",
      header: t("places.keys.issued"),
      cell: ({ row }) => <Time value={row.original.issuedAt} />,
    },
    {
      accessorKey: "lastExchangedAt",
      header: t("places.keys.lastSignIn"),
      cell: ({ row }) =>
        row.original.lastExchangedAt ? (
          <Time value={row.original.lastExchangedAt} />
        ) : (
          <span className="text-muted-foreground">
            {t("places.keys.never")}
          </span>
        ),
    },
    {
      id: "actions",
      header: () => <span className="sr-only">{t("places.keys.actions")}</span>,
      enableSorting: false,
      cell: ({ row }) =>
        canRevoke && row.original.state !== "revoked" ? (
          <RevokeKey org={org} operator={operator} kid={row.original.kid} />
        ) : null,
    },
  ];

  return (
    <div className="flex flex-col gap-4">
      <div className="flex justify-end">
        {canIssue && (
          <Button asChild variant="outline">
            <Link href={live.length === 0 ? setupHref : `${setupHref}?rotate`}>
              {live.length === 0 ? <KeyRound /> : <RefreshCw />}
              {live.length === 0
                ? t("places.keys.issue")
                : live.length >= MAX_LIVE_KEYS
                  ? t("places.keys.replace")
                  : t("places.keys.rotate")}
            </Link>
          </Button>
        )}
      </div>
      <DataTable
        label={t("places.keys.table")}
        columns={columns}
        data={keys}
        getRowId={(key) => key.kid}
        empty={<EmptyState icon={KeyRound} title={t("places.keys.empty")} />}
      />
    </div>
  );
}
