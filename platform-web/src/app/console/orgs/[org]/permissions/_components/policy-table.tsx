"use client";

import Link from "next/link";
import { ShieldCheck } from "lucide-react";

import { DataTable, type ColumnDef } from "@/components/data-table";
import type { IamPolicy } from "@/features/orgs";

import type { Translate } from "@/lib/messages";
import { useTranslator } from "@/lib/messages/locale-context";

import { EmptyState } from "../../../../_components/empty-state";
import { POLICY_KIND_LABEL } from "./policy-kind";
import { POLICY_STATUS_LABEL, PolicyStatus } from "./policy-status";

/** A policy as its row reads it, with the address its page is at. */
export type PolicyRow = { policy: IamPolicy; href: string };

const columns = (t: Translate): ColumnDef<PolicyRow, unknown>[] => [
  {
    id: "name",
    header: t("permissions.col.policy"),
    accessorFn: (row) => row.policy.name,
    // The identifier is on the policy's own page.
    cell: ({ row }) => (
      <Link
        href={row.original.href}
        // 24px tall, the size WCAG 2.2 asks of a target.
        className="inline-flex min-h-6 items-center font-medium underline-offset-4 hover:underline focus-visible:underline"
      >
        {row.original.policy.name}
      </Link>
    ),
  },
  {
    id: "kind",
    header: t("permissions.col.kind"),
    accessorFn: (row) => t(POLICY_KIND_LABEL[row.policy.kind]),
  },
  {
    id: "status",
    header: t("permissions.col.status"),
    accessorFn: (row) => t(POLICY_STATUS_LABEL[row.policy.status]),
    cell: ({ row }) => <PolicyStatus status={row.original.policy.status} />,
  },
  {
    id: "version",
    header: t("permissions.col.defaultVersion"),
    accessorFn: (row) => row.policy.defaultVersion,
    cell: ({ row }) => (
      <span className="font-mono tabular-nums">
        v{row.original.policy.defaultVersion}
      </span>
    ),
  },
];

/**
 * The organization's policies by name, each opening its own page, with
 * what each is, where it stands and the version it decides by while
 * active.
 */
export function PolicyTable({ rows }: { rows: PolicyRow[] }) {
  const t = useTranslator();
  return (
    <DataTable
      label={t("permissions.table")}
      columns={columns(t)}
      data={rows}
      getRowId={(row) => row.policy.id}
      search={{ placeholder: t("permissions.search") }}
      empty={<EmptyState icon={ShieldCheck} title={t("permissions.empty")} />}
    />
  );
}
