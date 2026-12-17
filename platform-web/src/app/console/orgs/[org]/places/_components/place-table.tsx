"use client";

import { Server as ServerIcon } from "lucide-react";
import Link from "next/link";

import { DataTable, type ColumnDef } from "@/components/data-table";
import { StatusDot, type StatusTone } from "@/components/status-dot";
import { Time } from "@/components/time";

import { EmptyState } from "../../../../_components/empty-state";
import {
  ReportsNotice,
  reportOf,
  useOperatorReports,
  type ReportsRead,
  type ReportsSource,
} from "./operator-reports";
import type { OperatorRow } from "./operator-pairs";

/** One instance of an installed app. */
export type AppPlace = {
  kind: "app";
  identifier: string;
  name: string;
  app: string;
  href: string;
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

const KIND_LABEL: Record<Place["kind"], string> = {
  cluster: "Cluster",
  app: "App",
};

/** The name a row is sorted and searched by. */
function nameOf(place: Place): string {
  switch (place.kind) {
    case "cluster": {
      const { manager, controlService, identifier } = place.operator;
      return `${manager?.name ?? ""} ${identifier} ${controlService?.name ?? ""} ${controlService?.identifier ?? ""}`;
    }
    case "app":
      return `${place.name} ${place.identifier} ${place.app}`;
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

function Sub({ children }: { children: React.ReactNode }) {
  return <span className="text-xs text-muted-foreground">{children}</span>;
}

function runs(bots: number): string {
  return `Runs ${bots} ${bots === 1 ? "bot" : "bots"}`;
}

/** A place's name over how many bots it runs, where that is known. */
function Named({
  name,
  bots,
}: {
  name: React.ReactNode;
  bots?: React.ReactNode;
}) {
  return (
    <div className="flex min-w-0 flex-col gap-0.5 py-1.5">
      <span className="font-medium wrap-anywhere">{name}</span>
      {bots !== undefined && <Sub>{bots}</Sub>}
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
          bots={place.bots === undefined ? undefined : runs(place.bots)}
        />
      );
    }
    case "app":
      return (
        <Named
          name={
            <Link href={place.href} className={LINK}>
              {place.name}
            </Link>
          }
          bots={place.bots === undefined ? undefined : runs(place.bots)}
        />
      );
  }
}

/** One state per row: dot, word, and one short sentence. */
function State({
  tone,
  word,
  children,
}: {
  tone: StatusTone;
  word: string;
  children: React.ReactNode;
}) {
  return (
    <div className="flex flex-wrap items-center gap-x-1.5">
      <StatusDot tone={tone} label={word} />
      <span className="text-xs text-muted-foreground">· {children}</span>
    </div>
  );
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
  if (reports?.status === "loading") {
    return <span className="text-muted-foreground">Checking…</span>;
  }
  const report = reports === null ? null : reportOf(reports, operator.grn);
  if (report?.status === "control-service") {
    return (
      <State tone="neutral" word="Control service">
        not a cluster of its own
      </State>
    );
  }
  const at =
    report?.status === "reported" ? report.report?.lastContactAt : undefined;
  if (at !== undefined) {
    return (
      <State tone="ok" word="Connected">
        last contact <Time value={at} />
      </State>
    );
  }
  // A read that failed may be hiding a contact, so nothing is claimed.
  if (
    report?.status === "unchecked" &&
    reports?.answers.some((answer) => answer.read.status !== "ok")
  ) {
    return (
      <State tone="neutral" word="Not checked">
        its last contact was not read
      </State>
    );
  }
  if (!operator.controlService) {
    return (
      <State tone="neutral" word="Not connected">
        its control service has not connected yet
      </State>
    );
  }
  if (!operator.manager) {
    return (
      <State tone="neutral" word="Not connected">
        its cluster manager is not registered
      </State>
    );
  }
  if (report === null) {
    return (
      <State tone="neutral" word="Not checked">
        you are not shown its last contact
      </State>
    );
  }
  if (report.status !== "reported") {
    return (
      <State tone="neutral" word="Not checked">
        its last contact was not read
      </State>
    );
  }
  return (
    <State tone="neutral" word="No report yet">
      no contact is recorded
    </State>
  );
}

function StatusCell({
  place,
  reports,
}: {
  place: Place;
  reports: ReportsRead | null;
}) {
  switch (place.kind) {
    case "cluster":
      return <ClusterState operator={place.operator} reports={reports} />;
    case "app":
      if (place.lastContact === undefined) {
        return (
          <State tone="neutral" word="Not checked">
            its last contact was not read
          </State>
        );
      }
      if (place.lastContact === null) {
        return (
          <State tone="neutral" word="No report yet">
            it has not made contact
          </State>
        );
      }
      return (
        <State tone="ok" word="Connected">
          last contact <Time value={place.lastContact} />
        </State>
      );
  }
}

/**
 * Every place of the organization, one row each (ADR-0204): a cluster
 * as its manager and the control service whose record names it
 * (ADR-0124), and an app instance. A row is the place's name over how many bots it runs;
 * identifiers are on the place's own page, and search still matches
 * them. Where `reports` is given, a cluster's status says when it last
 * made contact (#1047); a page passes null where the server denies the
 * caller that read.
 */
export function PlaceTable({
  placesHref,
  places,
  reports,
}: {
  placesHref: string;
  places: Place[];
  reports: ReportsSource | null;
}) {
  const read = useOperatorReports(reports);
  const columns: ColumnDef<Place, unknown>[] = [
    {
      id: "place",
      header: "Place",
      accessorFn: nameOf,
      cell: ({ row }) => (
        <PlaceCell place={row.original} placesHref={placesHref} />
      ),
    },
    {
      id: "kind",
      header: "Kind",
      accessorFn: (place) => KIND_LABEL[place.kind],
      cell: ({ row: { original: place } }) => (
        <div className="flex flex-col gap-0.5">
          {KIND_LABEL[place.kind]}
          {place.kind === "app" && <Sub>{place.app}</Sub>}
        </div>
      ),
    },
    {
      id: "status",
      header: "Status",
      enableSorting: false,
      enableGlobalFilter: false,
      cell: ({ row }) => <StatusCell place={row.original} reports={read} />,
    },
  ];

  return (
    <div className="flex flex-col gap-4">
      {read !== null && (
        <ReportsNotice read={read} operatorsHref={placesHref} />
      )}
      <DataTable
        label="Places"
        columns={columns}
        data={places}
        getRowId={idOf}
        search={{ placeholder: "Search places" }}
        empty={<EmptyState icon={ServerIcon} title="No places yet" />}
      />
    </div>
  );
}
