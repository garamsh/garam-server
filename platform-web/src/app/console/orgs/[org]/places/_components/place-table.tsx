"use client";

import { Server as ServerIcon } from "lucide-react";
import Link from "next/link";

import { DataTable, type ColumnDef } from "@/components/data-table";
import { StatusDot } from "@/components/status-dot";
import { Time } from "@/components/time";

import { EmptyState } from "../../../../_components/empty-state";
import { RevokeSupervisor, WithdrawJoinRequest } from "./host-actions";
import {
  LastContact,
  ReportsNotice,
  reportOf,
  useOperatorReports,
  type ReportsRead,
  type ReportsSource,
} from "./operator-reports";
import type { OperatorIdentity, OperatorRow } from "./operator-pairs";

/** The agent a PC runs, as the page names it. */
export type PlaceAgent = { name: string; href: string };

/** A PC with a supervisor registered, decided on the server. */
export type PcPlace = {
  kind: "pc";
  identifier: string;
  hostName: string;
  active: boolean;
  placement: string;
  agent: PlaceAgent;
  epoch: number;
  lastActivatedAt: string | null;
};

/** A PC waiting to join: an approval nobody has spent yet. */
export type JoinRequestPlace = {
  kind: "join";
  id: string;
  hostName: string;
  placement: string;
  agent: PlaceAgent;
  /** Set for a replacement: the PC it replaces and at which epoch. */
  replaces: string | null;
  expiresAt: string;
};

/** One instance of an installed app. */
export type AppPlace = {
  kind: "app";
  identifier: string;
  name: string;
  app: string;
  href: string;
  /** Null where it never made contact, undefined where not read. */
  lastContact: string | null | undefined;
};

/** One row of the places list. */
export type Place =
  | { kind: "cluster"; operator: OperatorRow }
  | PcPlace
  | JoinRequestPlace
  | AppPlace;

const KIND_LABEL: Record<Place["kind"], string> = {
  cluster: "Cluster",
  pc: "PC",
  join: "PC",
  app: "App",
};

/** The control service's host, which is what tells two endpoints apart. */
function endpointHost(endpoint: string): string {
  try {
    return new URL(endpoint).host;
  } catch {
    return endpoint;
  }
}

/** The name a row is sorted and searched by. */
function nameOf(place: Place): string {
  switch (place.kind) {
    case "cluster": {
      const { manager, controlService, identifier } = place.operator;
      return `${manager?.name ?? ""} ${identifier} ${controlService?.name ?? ""} ${controlService?.identifier ?? ""}`;
    }
    case "pc":
      return `${place.hostName} ${place.identifier} ${place.agent.name}`;
    case "join":
      return `${place.hostName} ${place.agent.name}`;
    case "app":
      return `${place.name} ${place.identifier} ${place.app}`;
  }
}

function idOf(place: Place): string {
  switch (place.kind) {
    case "cluster":
      return place.operator.grn;
    case "pc":
      return `pc ${place.identifier}`;
    case "join":
      return `join ${place.id}`;
    case "app":
      return `app ${place.app} ${place.identifier}`;
  }
}

const LINK = "underline-offset-4 hover:underline focus-visible:underline";

function Sub({ children }: { children: React.ReactNode }) {
  return <span className="text-xs text-muted-foreground">{children}</span>;
}

/**
 * An identity by name, opening its own page, its identifier under it
 * and the host its control endpoint answers on where it has one.
 */
function Identity({
  identity,
  placesHref,
}: {
  identity: OperatorIdentity;
  placesHref: string;
}) {
  return (
    <div className="flex min-w-0 flex-col">
      <Link
        href={`${placesHref}/${identity.identifier}`}
        className={`font-medium wrap-anywhere ${LINK}`}
      >
        {identity.name}
      </Link>
      <span className="font-mono text-xs text-muted-foreground">
        {identity.identifier}
      </span>
      {identity.controlEndpoint && (
        <span className="font-mono text-xs text-muted-foreground">
          {endpointHost(identity.controlEndpoint)}
        </span>
      )}
    </div>
  );
}

function Runs({ agent, epoch }: { agent: PlaceAgent; epoch?: number }) {
  return (
    <Sub>
      Runs{" "}
      <Link href={agent.href} className={LINK}>
        {agent.name}
      </Link>
      {epoch !== undefined && `, epoch ${epoch}`}
    </Sub>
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
      const { manager, controlService, identifier } = place.operator;
      return (
        <div className="flex min-w-0 flex-col gap-1.5 py-1.5">
          {manager ? (
            <Identity identity={manager} placesHref={placesHref} />
          ) : (
            <div className="flex min-w-0 flex-col">
              <span className="text-muted-foreground">Not registered</span>
              <span className="font-mono text-xs text-muted-foreground">
                {identifier}
              </span>
            </div>
          )}
          {controlService ? (
            <div className="flex min-w-0 flex-col border-l pl-3">
              <Sub>Control service</Sub>
              <Identity identity={controlService} placesHref={placesHref} />
            </div>
          ) : (
            <Sub>Control service not connected</Sub>
          )}
        </div>
      );
    }
    case "pc":
    case "join":
      return (
        <div className="flex flex-col gap-0.5 py-1.5">
          <span className="font-medium">{place.hostName}</span>
          {place.kind === "pc" && (
            <span className="font-mono text-xs text-muted-foreground">
              {place.identifier}
            </span>
          )}
          <Sub>{place.placement}</Sub>
          <Runs
            agent={place.agent}
            epoch={place.kind === "pc" ? place.epoch : undefined}
          />
          {place.kind === "join" && place.replaces && (
            <Sub>{place.replaces}</Sub>
          )}
        </div>
      );
    case "app":
      return (
        <div className="flex flex-col gap-0.5 py-1.5">
          <Link href={place.href} className={`font-medium ${LINK}`}>
            {place.name}
          </Link>
          <span className="font-mono text-xs text-muted-foreground">
            {place.identifier}
          </span>
          <Sub>{place.app}</Sub>
        </div>
      );
  }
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
      if (reports === null) {
        return <span className="text-muted-foreground">—</span>;
      }
      return (
        <div className="flex flex-col gap-0.5">
          <Sub>Last contact</Sub>
          <LastContact state={reportOf(reports, place.operator.grn)} />
        </div>
      );
    case "pc":
      return (
        <div className="flex flex-col gap-0.5">
          <StatusDot
            tone={place.active ? "ok" : "neutral"}
            label={place.active ? "Active" : "Revoked"}
          />
          <Sub>
            {place.lastActivatedAt ? (
              <>
                Last activated <Time value={place.lastActivatedAt} />
              </>
            ) : (
              "Never activated"
            )}
          </Sub>
        </div>
      );
    case "join":
      return (
        <div className="flex flex-col gap-0.5">
          <StatusDot tone="info" label="Waiting for the PC" />
          <Sub>
            Expires <Time value={place.expiresAt} />
          </Sub>
        </div>
      );
    case "app":
      if (place.lastContact === undefined) {
        return <span className="text-muted-foreground">Not checked</span>;
      }
      if (place.lastContact === null) {
        return <span className="text-muted-foreground">No contact yet</span>;
      }
      return (
        <div className="flex flex-col gap-0.5">
          <Sub>Last contact</Sub>
          <Time value={place.lastContact} />
        </div>
      );
  }
}

/**
 * Every place of the organization, one row each (ADR-0204): a cluster
 * as its manager and the control service whose record names it
 * (ADR-0124), a PC with its supervisor, a PC waiting to join, and an
 * app instance. A name is what the organization calls a place and two
 * may share one, so the identifier stands under it. Where `reports` is
 * given, a cluster's status says when it last made contact (#1047); a
 * page passes null where the server denies the caller that read.
 * `denied` is why a PC's controls are inactive.
 */
export function PlaceTable({
  org,
  placesHref,
  places,
  reports,
  denied,
}: {
  org: string;
  placesHref: string;
  places: Place[];
  reports: ReportsSource | null;
  denied: string | null;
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
      cell: ({ row }) => KIND_LABEL[row.original.kind],
    },
    {
      id: "status",
      header: "Status",
      enableSorting: false,
      enableGlobalFilter: false,
      cell: ({ row }) => <StatusCell place={row.original} reports={read} />,
    },
    {
      id: "actions",
      header: () => <span className="sr-only">Actions</span>,
      enableSorting: false,
      enableGlobalFilter: false,
      cell: ({ row: { original: place } }) => {
        if (place.kind === "join") {
          return (
            <WithdrawJoinRequest
              org={org}
              enrollment={place.id}
              hostName={place.hostName}
              denied={denied}
            />
          );
        }
        if (place.kind === "pc" && place.active) {
          return (
            <RevokeSupervisor
              org={org}
              supervisor={place.identifier}
              hostName={place.hostName}
              agentName={place.agent.name}
              denied={denied}
            />
          );
        }
        return null;
      },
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
