"use client";

import { Server as ServerIcon } from "lucide-react";
import Link from "next/link";

import {
  SettingsEmpty,
  SettingsList,
  SettingsRow,
  SettingsTile,
} from "@garam/design/settings/frame.tsx";

import { StatusDot, type StatusTone } from "@/components/status-dot";
import { useTranslator } from "@/lib/messages/locale-context";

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

function idOf(place: Place): string {
  switch (place.kind) {
    case "cluster":
      return place.operator.grn;
    case "app":
      return `app ${place.app} ${place.identifier}`;
  }
}

const LINK = "underline-offset-4 hover:underline focus-visible:underline";

function PlaceName({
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
      return identity ? (
        <Link href={`${placesHref}/${identity.identifier}`} className={LINK}>
          {identity.name}
        </Link>
      ) : (
        identifier
      );
    }
    case "app":
      return place.href === undefined ? (
        place.name
      ) : (
        <Link href={place.href} className={LINK}>
          {place.name}
        </Link>
      );
  }
}

/** The number of bots a place runs, leading to those bots. */
function BotCount({ place, botsHref }: { place: Place; botsHref: string }) {
  const t = useTranslator();
  const identifier =
    place.kind === "app" ? place.identifier : place.operator.identifier;
  if (place.bots === undefined) return null;
  return (
    <Link
      href={`${botsHref}?runs=${encodeURIComponent(identifier)}`}
      aria-label={t("places.bots.open", { count: place.bots })}
      className="underline underline-offset-4"
    >
      {t("places.bots.count", { count: place.bots })}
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

function PlaceState({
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
 * (ADR-0124), and a connector's instance. A row is the place's name,
 * how many bots it runs, its state and, for an instance, what a person
 * does with it. Where `reports` is given, a manager's state follows its
 * last contact (#1047); a page passes null where the server denies the
 * caller that read.
 */
export function PlaceList({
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
  return (
    <div className="flex flex-col gap-3">
      {read !== null && (
        <ReportsNotice read={read} operatorsHref={placesHref} />
      )}
      {places.length === 0 ? (
        <SettingsEmpty>{t("places.empty")}</SettingsEmpty>
      ) : (
        <SettingsList label={t("places.table")}>
          {places.map((place) => (
            <li key={idOf(place)}>
              <SettingsRow
                leading={
                  <SettingsTile>
                    <ServerIcon />
                  </SettingsTile>
                }
                title={
                  <span className="min-w-0 wrap-anywhere">
                    <PlaceName place={place} placesHref={placesHref} />
                  </span>
                }
                detail={
                  <span className="flex flex-wrap gap-x-2">
                    {place.kind === "app" && place.app !== undefined && (
                      <span>{place.app}</span>
                    )}
                    <BotCount place={place} botsHref={botsHref} />
                  </span>
                }
                wrap
              >
                <span data-slot="place-state">
                  <PlaceState place={place} reports={read} />
                </span>
                {place.kind === "app" && (
                  <ClusterRowMenu
                    org={org}
                    installation={place.installation}
                    instance={place.identifier}
                    name={place.name}
                    version={place.version}
                    upgradable={place.app === undefined}
                    canDisconnect={place.canDisconnect}
                  />
                )}
              </SettingsRow>
            </li>
          ))}
        </SettingsList>
      )}
    </div>
  );
}
