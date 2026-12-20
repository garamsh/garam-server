"use client";

import { Laptop, Terminal } from "lucide-react";

import { DataTable, type ColumnDef } from "@/components/data-table";
import { Time } from "@/components/time";
import { Badge } from "@garam/design/ui/badge";
import { Button } from "@garam/design/ui/button";
import {
  revokeSession,
  type RevokeSessionState,
} from "@/features/auth/actions";
import type { Session } from "@/features/auth";

import type { Translate } from "@/lib/messages";
import { useTranslator } from "@/lib/messages/locale-context";

import { ActionDialog } from "../../_components/action-dialog";
import { EmptyState } from "../../_components/empty-state";

const initialState: RevokeSessionState = { status: "idle" };

/** What a session is called in its row and its dialog. */
function sessionName(t: Translate, session: Session): string {
  if (session.kind === "browser") return t("sessions.browser");
  return session.name
    ? t("sessions.cliOn", { name: session.name })
    : t("sessions.cli");
}

function RevokeButton({ session }: { session: Session }) {
  const t = useTranslator();
  const name = sessionName(t, session);
  return (
    <ActionDialog<RevokeSessionState>
      trigger={
        <Button
          type="button"
          variant="ghost"
          size="sm"
          aria-label={t(
            session.current
              ? "sessions.revokeLabelCurrent"
              : "sessions.revokeLabel",
            { name },
          )}
        >
          {t("sessions.revoke")}
        </Button>
      }
      title={t("sessions.revokeTitle", { name })}
      description={
        <p>
          {session.current
            ? t("sessions.revokeHere")
            : t("sessions.revokeElsewhere")}
        </p>
      }
      action={revokeSession}
      initialState={initialState}
      fields={{ session: session.id }}
      confirmLabel={t("sessions.revokeConfirm")}
      pendingLabel={t("sessions.revoking")}
      destructive
      done={(state) => state.status === "revoked"}
    />
  );
}

const columns = (t: Translate): ColumnDef<Session, unknown>[] => [
  {
    id: "session",
    header: t("sessions.col.session"),
    accessorFn: (row) => sessionName(t, row),
    cell: ({ row: { original: row } }) => (
      <span className="flex items-center gap-2">
        {row.kind === "cli" ? (
          <Terminal aria-hidden className="size-4 text-muted-foreground" />
        ) : (
          <Laptop aria-hidden className="size-4 text-muted-foreground" />
        )}
        {sessionName(t, row)}
        {row.current && (
          <Badge variant="outline">{t("sessions.current")}</Badge>
        )}
      </span>
    ),
  },
  {
    id: "created",
    header: t("sessions.col.created"),
    accessorFn: (row) => row.createdAt,
    cell: ({ row: { original: row } }) => <Time value={row.createdAt} />,
  },
  {
    id: "expires",
    header: t("sessions.col.expires"),
    accessorFn: (row) => row.expiresAt,
    cell: ({ row: { original: row } }) => <Time value={row.expiresAt} />,
  },
  {
    id: "actions",
    header: () => <span className="sr-only">{t("sessions.col.actions")}</span>,
    enableSorting: false,
    cell: ({ row: { original: row } }) => <RevokeButton session={row} />,
  },
];

/** The person's sessions, the current one marked, each revocable. */
export function SessionTable({ sessions }: { sessions: Session[] }) {
  const t = useTranslator();
  return (
    <DataTable
      label={t("sessions.table")}
      columns={columns(t)}
      data={sessions}
      getRowId={(row) => row.id}
      empty={<EmptyState icon={Laptop} title={t("sessions.empty")} />}
    />
  );
}
