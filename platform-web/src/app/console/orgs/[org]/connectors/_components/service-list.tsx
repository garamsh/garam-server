"use client";

import { ChevronRight } from "lucide-react";
import Link from "next/link";
import { useId, useState } from "react";

import {
  SettingsList,
  SettingsRow,
  SettingsTile,
} from "@garam/design/settings/frame.tsx";

import { Button } from "@garam/design/ui/button";
import { StatusDot } from "@/components/status-dot";
import type { App, Bot, Connection, ConnectionProvider } from "@/features/orgs";
import type { Locale } from "@/lib/locale";
import { useTranslator } from "@/lib/messages/locale-context";

import { orgHref } from "../../../../_components/navigation";
import {
  InstallDialog,
  type InstallableApp,
} from "../services/_components/install-dialog";
import { appDescription } from "./app-description";
import {
  ConnectDialog,
  ConnectionDetails,
  ConsentNotes,
  Reconnect,
} from "./connections";

/**
 * One connector the organization may install, and whether it did;
 * absent where that was not read.
 */
export type ServiceApp = InstallableApp &
  Pick<App, "grn"> & { installed: boolean | undefined };

const LINK = "underline-offset-4 hover:underline focus-visible:underline";

/**
 * Every service of the organization in one list, one row each: its
 * name, one line of what it is, and at the end of the row either its
 * state or the one thing to do with it. The accounts it connected come
 * first, then the services it may connect, then the connectors it may
 * install (ADR-0192).
 *
 * `connections` is absent where garam did not answer them, and no
 * service is then offered to connect, since one may be connected
 * already. `canWrite` and `canInstall` are false only where the server
 * denied the action (ADR-0103). A connector not known to be installed
 * or not carries neither a state nor an install.
 */
export function ServiceList({
  org,
  locale,
  connections,
  connectedBy,
  providers,
  bots,
  apps,
  appsHref,
  projects,
  canWrite,
  canInstall,
  unfolded,
}: {
  org: string;
  locale: Locale;
  connections: Connection[] | undefined;
  /** Who connected each, by name, under the connection's name. */
  connectedBy: Readonly<Record<string, string>>;
  providers: ConnectionProvider[];
  bots: Bot[] | undefined;
  apps: ServiceApp[];
  appsHref: string;
  projects: { grn: string; name: string }[];
  canWrite: boolean;
  canInstall: boolean;
  /** The connection a finished connect came back with. */
  unfolded: string | undefined;
}) {
  const t = useTranslator();
  // A service that asks to be named where its content is shown is not
  // offered: the console draws no such line.
  const unconnected = connections
    ? providers.filter(
        (provider) =>
          !provider.attribution &&
          !connections.some((each) => each.provider === provider.id),
      )
    : [];
  return (
    <SettingsList label={t("connections.list")}>
      {connections?.map((connection) => (
        <ConnectionRow
          key={`connection ${connection.name}`}
          org={org}
          locale={locale}
          connection={connection}
          connectedBy={connectedBy[connection.name] ?? ""}
          provider={providers.find((p) => p.id === connection.provider)}
          bots={bots}
          canWrite={canWrite}
          unfolded={connection.name === unfolded}
        />
      ))}
      {unconnected.map((provider) => (
        <Row
          key={`provider ${provider.id}`}
          letter={provider.displayName}
          name={provider.displayName}
          line={t(
            provider.slackApp ? "slackChannels.app" : "connections.offered",
          )}
          end={
            canWrite ? (
              <ConnectDialog org={org} provider={provider} />
            ) : (
              <StatusDot tone="neutral" label={t("connections.notConnected")} />
            )
          }
        />
      ))}
      {apps.map((app) => (
        <Row
          key={`app ${app.slug}`}
          letter={app.name}
          name={
            app.installed ? (
              <Link href={`${appsHref}/${app.slug}`} className={LINK}>
                {app.name}
              </Link>
            ) : (
              app.name
            )
          }
          line={appDescription(t, app) || t("apps.noDescription")}
          end={
            app.installed === undefined ? null : app.installed ? (
              <StatusDot tone="ok" label={t("connections.connected")} />
            ) : canInstall ? (
              <InstallDialog org={org} app={app} projects={projects} />
            ) : (
              <StatusDot tone="neutral" label={t("apps.notInstalled")} />
            )
          }
        />
      ))}
    </SettingsList>
  );
}

function Row({
  letter,
  name,
  line,
  end,
  children,
}: {
  /** What the row's tile takes its letter from. */
  letter: string;
  name: React.ReactNode;
  line: React.ReactNode;
  end: React.ReactNode;
  children?: React.ReactNode;
}) {
  return (
    <li>
      <SettingsRow
        leading={
          <SettingsTile>{letter.slice(0, 1).toUpperCase()}</SettingsTile>
        }
        title={name}
        detail={line}
        wrap
      >
        <div className="shrink-0">{end}</div>
      </SettingsRow>
      {children && <div className="px-4.5 pb-4">{children}</div>}
    </li>
  );
}

function hasConsentNotes(provider: ConnectionProvider | undefined) {
  return provider?.everyScope || provider?.chosenThereForEveryone;
}

/** A connected account; its name unfolds what is kept of it. */
function ConnectionRow({
  org,
  locale,
  connection,
  connectedBy,
  provider,
  bots,
  canWrite,
  unfolded,
}: {
  org: string;
  locale: Locale;
  connection: Connection;
  connectedBy: string;
  provider: ConnectionProvider | undefined;
  bots: Bot[] | undefined;
  canWrite: boolean;
  unfolded: boolean;
}) {
  const t = useTranslator();
  const [open, setOpen] = useState(unfolded);
  const lineId = useId();
  const service = provider?.displayName ?? connection.provider;
  // A name that only repeats the service's says nothing under it.
  const account =
    connection.name.toLowerCase() === service.toLowerCase()
      ? []
      : [connection.name];
  const lapsed = connection.status === "reconnect_needed";
  const { allBots, bots: chosen } = connection.allowList;
  const allowed = allBots
    ? t("connections.allowedAll")
    : chosen.length === 0
      ? t("connections.allowedNone")
      : t("connections.allowedSome", { count: String(chosen.length) });
  return (
    <Row
      letter={service}
      name={
        <button
          type="button"
          aria-expanded={open}
          // Two accounts of one service share its name.
          aria-describedby={lineId}
          onClick={() => setOpen(!open)}
          className="flex cursor-pointer items-center gap-1 rounded-sm text-left outline-none focus-visible:ring-3 focus-visible:ring-ring/50"
        >
          {service}
          <ChevronRight
            aria-hidden
            className={
              open
                ? "size-4 rotate-90 text-muted-foreground"
                : "size-4 text-muted-foreground"
            }
          />
        </button>
      }
      line={
        <span id={lineId}>
          {[
            ...account,
            ...(connection.slackApp ? [t("slackChannels.app")] : []),
            lapsed ? t("connections.reconnectNeededHint") : allowed,
          ].join(", ")}
        </span>
      }
      end={
        !lapsed ? (
          <div className="flex items-center gap-3">
            <StatusDot tone="ok" label={t("connections.connected")} />
            {connection.slackApp && (
              <Button asChild variant="outline" size="sm">
                <Link
                  href={orgHref(
                    org,
                    `connectors/connections/${connection.name}`,
                  )}
                >
                  {t("slackChannels.title")}
                </Link>
              </Button>
            )}
          </div>
        ) : canWrite ? (
          <Reconnect
            org={org}
            name={connection.name}
            provider={connection.provider}
            primary
          />
        ) : (
          <StatusDot tone="warn" label={t("connections.reconnectNeeded")} />
        )
      }
    >
      {open ? (
        <ConnectionDetails
          org={org}
          locale={locale}
          connection={connection}
          connectedBy={connectedBy}
          provider={provider}
          bots={bots}
          canWrite={canWrite}
        />
      ) : lapsed && canWrite && hasConsentNotes(provider) ? (
        // The row's own press sends the person to the consent page.
        <ConsentNotes provider={provider} />
      ) : null}
    </Row>
  );
}
