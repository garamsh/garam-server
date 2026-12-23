"use client";

import { Server as ServerIcon } from "lucide-react";
import Link from "next/link";

import { DataTable, type ColumnDef } from "@/components/data-table";
import { StatusDot, type StatusTone } from "@/components/status-dot";
import { useTranslator } from "@/lib/messages/locale-context";

import { EmptyState } from "../../../../../_components/empty-state";
import {
  ReportsNotice,
  reportOf,
  useOperatorReports,
  type ReportsRead,
  type ReportsSource,
} from "./operator-reports";
import { ClusterRowMenu } from "./cluster-row-menu";
import type { OperatorRow } from "./operator-pairs";

/** One instance of an installed connector. */
export type AppPlace = {
  kind: "app";
  identifier: string;
  name: string;
  /** Its connector's name, where it is not the connector program's. */
  app: string | undefined;
  /** Its connector. */
  installation: string;
  /** Its page; a cluster of the connector program has none. */
  href: string | undefined;
  /** Why a model route it reported cannot be used. */
  modelTrouble: string | undefined;
  /** The connector's last reported version. */
  version: string | undefined;
  canDisconnect: boolean;
  /** Undefined where its declared bots were not read. */
  bots: number | undefined;
  /** Null where it never made contact, undefined where not read. */
  lastContact: string | null | undefined;
};

/** One row of the places list. */
export type Place =
  | {
      kind: "cluster";
      operator: OperatorRow;
      /** Undefined where the organization's bots were not read. */
      bots: number | undefined;
    }
  | AppPlace;

/** The name a row is sorted and searched by. */
function nameOf(place: Place): string {
  switch (place.kind) {
    case "cluster": {
      const { manager, controlService, identifier } = place.operator;
      return `${manager?.name ?? ""} ${identifier} ${controlService?.name ?? ""} ${controlService?.identifier ?? ""}`;
    }
    case "app":
      return `${place.name} ${place.identifier} ${place.app ?? ""}`;
  }
}

function idOf(place: Place): string {
  switch (place.kind) {
    case "cluster":
      return place.operator.grn;
    case "app":
      return `app ${place.app} ${place.identifier}`;
  }
}

const LINK = "underline-offset-4 hover:underline focus-visible:underline";

function Named({ name, of }: { name: React.ReactNode; of?: React.ReactNode }) {
  return (
    <div className="flex min-w-0 flex-col gap-1">
      <span className="font-medium wrap-anywhere">{name}</span>
      {of !== undefined && (
        <span className="text-xs text-muted-foreground">{of}</span>
      )}
    </div>
  );
}

function PlaceCell({
  place,
  placesHref,
}: {
  place: Place;
  placesHref: string;
}) {
  switch (place.kind) {
    case "cluster": {
      // Where no manager is registered, the control service that still
      // names one is the only record left, and its page stays linked.
      const { manager, controlService, identifier } = place.operator;
      const identity = manager ?? controlService;
      return (
        <Named
          name={
            identity ? (
              <Link
                href={`${placesHref}/${identity.identifier}`}
                className={LINK}
              >
                {identity.name}
              </Link>
            ) : (
              identifier
            )
          }
        />
      );
    }
    case "app":
      return (
        <Named
          name={
            place.href === undefined ? (
              place.name
            ) : (
              <Link href={place.href} className={LINK}>
                {place.name}
              </Link>
            )
          }
          of={place.app}
        />
      );
  }
}

/** The number of bots a place runs, leading to those bots. */
function BotsCell({ place, botsHref }: { place: Place; botsHref: string }) {
  const t = useTranslator();
  const identifier =
    place.kind === "app" ? place.identifier : place.operator.identifier;
  if (place.bots === undefined) {
    return <span className="text-muted-foreground">—</span>;
  }
  return (
    <Link
      href={`${botsHref}?runs=${encodeURIComponent(identifier)}`}
      aria-label={t("places.bots.open", { count: place.bots })}
      className="underline underline-offset-4"
    >
      {place.bots}
    </Link>
  );
}

/** One state per row: dot and word. */
function State({ tone, word }: { tone: StatusTone; word: string }) {
  return <StatusDot tone={tone} label={word} />;
}

/**
 * A cluster's one state. A contact a control service recorded for it is
 * said first; without one, it is connected only once a control service's
 * record names it (ADR-0124). A null read is one the server denies the
 * caller.
 */
function ClusterState({
  operator,
  reports,
}: {
  operator: OperatorRow;
  reports: ReportsRead | null;
}) {
  const t = useTranslator();
  if (reports?.status === "loading") {
    return (
      <span className="text-muted-foreground">{t("places.checking")}</span>
    );
  }
  const report = reports === null ? null : reportOf(reports, operator.grn);
  if (report?.status === "control-service") {
    return <State tone="neutral" word={t("places.state.controlService")} />;
  }
  const at =
    report?.status === "reported" ? report.report?.lastContactAt : undefined;
  if (at !== undefined) {
    return <State tone="ok" word={t("places.state.connected")} />;
  }
  // A read that failed may be hiding a contact, so nothing is claimed.
  if (
    report?.status === "unchecked" &&
    reports?.answers.some((answer) => answer.read.status !== "ok")
  ) {
    return <State tone="neutral" word={t("places.state.notChecked")} />;
  }
  if (!operator.controlService) {
    return <State tone="neutral" word={t("places.state.notConnected")} />;
  }
  if (!operator.manager) {
    return <State tone="neutral" word={t("places.state.notConnected")} />;
  }
  if (report === null) {
    return <State tone="neutral" word={t("places.state.notChecked")} />;
  }
  if (report.status !== "reported") {
    return <State tone="neutral" word={t("places.state.notChecked")} />;
  }
  return <State tone="neutral" word={t("places.state.noReport")} />;
}

function StatusCell({
  place,
  reports,
}: {
  place: Place;
  reports: ReportsRead | null;
}) {
  const t = useTranslator();
  switch (place.kind) {
    case "cluster":
      return <ClusterState operator={place.operator} reports={reports} />;
    case "app":
      if (place.lastContact === undefined) {
        return <State tone="neutral" word={t("places.state.notChecked")} />;
      }
      if (place.lastContact === null) {
        return <State tone="neutral" word={t("places.state.noReport")} />;
      }
      if (place.modelTrouble !== undefined) {
        return <State tone="warn" word={place.modelTrouble} />;
      }
      return <State tone="ok" word={t("places.state.connected")} />;
  }
}

/**
 * Every place of the organization, one row each (ADR-0204): a cluster
 * as its manager and the control service whose record names it
 * (ADR-0124), and a connector's instance. A row is the place's name, its
 * state, how many bots it runs and, for an instance, what a person does
 * with it. Search still matches identifiers. Where `reports` is given, a
 * manager's state follows its last contact (#1047); a page passes null
 * where the server denies the caller that read.
 */
export function PlaceTable({
  org,
  botsHref,
  placesHref,
  places,
  reports,
}: {
  org: string;
  /** The bot list, which a count narrows to its place. */
  botsHref: string;
  placesHref: string;
  places: Place[];
  reports: ReportsSource | null;
}) {
  const t = useTranslator();
  const read = useOperatorReports(reports);
  const columns: ColumnDef<Place, unknown>[] = [
    {
      id: "place",
      header: t("places.col.place"),
      accessorFn: nameOf,
      cell: ({ row }) => (
        <PlaceCell place={row.original} placesHref={placesHref} />
      ),
    },
    {
      id: "status",
      header: t("places.col.status"),
      enableSorting: false,
      enableGlobalFilter: false,
      cell: ({ row }) => <StatusCell place={row.original} reports={read} />,
    },
    {
      id: "bots",
      header: t("places.col.bots"),
      enableSorting: false,
      enableGlobalFilter: false,
      cell: ({ row }) => <BotsCell place={row.original} botsHref={botsHref} />,
    },
    {
      id: "actions",
      header: () => <span className="sr-only">{t("places.col.actions")}</span>,
      enableSorting: false,
      enableGlobalFilter: false,
      cell: ({ row: { original: place } }) =>
        place.kind === "app" ? (
          <ClusterRowMenu
            org={org}
            installation={place.installation}
            instance={place.identifier}
            name={place.name}
            version={place.version}
            upgradable={place.app === undefined}
            canDisconnect={place.canDisconnect}
          />
        ) : null,
    },
  ];

  return (
    <div className="flex flex-col gap-4">
      {read !== null && (
        <ReportsNotice read={read} operatorsHref={placesHref} />
      )}
      <DataTable
        label={t("places.table")}
        columns={columns}
        data={places}
        getRowId={idOf}
        search={{ placeholder: t("places.search") }}
        empty={<EmptyState icon={ServerIcon} title={t("places.empty")} />}
      />
    </div>
  );
}
