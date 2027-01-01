"use client";

import { useRouter } from "next/navigation";
import { useEffect, useRef, useState, useTransition } from "react";

import {
  SettingsButton,
  SettingsEmpty,
  SettingsFailure,
  SettingsList,
  SettingsPage,
  SettingsRow,
  SettingsSection,
} from "@garam/design/settings/frame.tsx";
import type { OrgExport } from "@/features/orgs";
import {
  cancelOrgExport,
  deleteOrgExport,
  prepareOrgExport,
  type DeleteOrgExportState,
  type OrgExportWrite,
} from "@/features/orgs/actions";
import {
  companyDataHref,
  companyFileHref,
  REFUSED_QUERY,
  RESUME_QUERY,
  resumedPress,
} from "@/lib/company-data-address";
import { useAddressValue, writeAddress } from "@/hooks/use-address";
import { useHydrated } from "@/hooks/use-hydrated";
import { useTranslator } from "@/lib/messages/locale-context";
import { orRefusal } from "@/lib/unsent-action";

import { ActionDialog } from "../../../../../_components/action-dialog";
import { IntentLink } from "../../../../../_components/intent-link";
import { rememberPress, takePress } from "./remembered-press";

/** One download as the list shows it, its times and size in words. */
export type ExportRow = {
  id: string;
  state: OrgExport["state"];
  asked: string;
  /** Absent where garam no longer knows the person. */
  by?: string;
  /** Whether the reader asked for it, who alone downloads it. */
  mine: boolean;
  /** Whether its making began. */
  started: boolean;
  size?: string;
  /** How many things could not be put in it. */
  missed: number;
  until?: string;
  deleted?: string;
};

/** How often the list is read again while a file is prepared. */
export const PREPARING_MS = 10_000;

const LINK = "underline underline-offset-4";

const initialState: DeleteOrgExportState = { status: "idle" };

/**
 * The organization's data: what one file holds and what it does not,
 * in the words of garam ADR-0484 decision 10, and its downloads.
 * Preparing and downloading each ask for a new sign-in, after which the
 * page goes on with the press.
 */
export function CompanyData({
  org,
  rows,
  next,
}: {
  org: string;
  rows: readonly ExportRow[];
  /** Where the older downloads are. */
  next?: string;
}) {
  const t = useTranslator();
  const hydrated = useHydrated();
  const router = useRouter();
  const [failure, setFailure] = useState<string>();
  const [busy, start] = useTransition();
  const preparing = rows.some((row) => row.state === "preparing");

  const send = (call: () => Promise<OrgExportWrite>) => {
    setFailure(undefined);
    writeAddress({ [REFUSED_QUERY]: null }, "replace");
    start(async () => {
      const state = await orRefusal(call());
      setFailure(state.status === "error" ? state.message : undefined);
    });
  };
  const prepare = () => {
    rememberPress(org, { act: "prepare" });
    send(async () => {
      const state = await prepareOrgExport(org);
      takePress(org, { act: "prepare" });
      return state;
    });
  };

  // A press that waited for a sign-in goes on here, once. It is one this
  // tab remembers: an address alone, which anybody may send an owner,
  // prepares and downloads nothing.
  // It waits out the hydration: until then the router doesn't follow the
  // history, and would write the address it opened with back.
  const resumed = useAddressValue(RESUME_QUERY);
  const go = useRef(prepare);
  useEffect(() => {
    go.current = prepare;
  });
  useEffect(() => {
    const press = resumedPress(resumed);
    if (!hydrated || press === null) return;
    writeAddress({ [RESUME_QUERY]: null }, "replace");
    if (!takePress(org, press)) return;
    if (press.act === "prepare") go.current();
    else onceLoaded(() => follow(companyFileHref(org, press.id)));
  }, [hydrated, org, resumed]);

  useEffect(() => {
    if (!preparing) return;
    const timer = setInterval(() => {
      if (!document.hidden) router.refresh();
    }, PREPARING_MS);
    return () => clearInterval(timer);
  }, [preparing, router]);

  const refused = useAddressValue(REFUSED_QUERY) !== null;
  return (
    <SettingsPage
      title={t("settings.data.title")}
      action={
        <SettingsButton
          variant="default"
          disabled={!hydrated || busy || preparing}
          onClick={prepare}
        >
          {t("settings.data.prepare")}
        </SettingsButton>
      }
    >
      <div className="flex max-w-prose flex-col gap-2 text-sm">
        <p>{t("settings.data.holds")}</p>
        <p>{t("settings.data.lacks")}</p>
        <p>{t("settings.data.told")}</p>
      </div>
      <SettingsSection title={t("settings.data.list")}>
        {(failure ?? refused) && (
          <SettingsFailure>
            {failure ?? t("settings.data.notBegun")}
          </SettingsFailure>
        )}
        {rows.length === 0 ? (
          <SettingsEmpty>{t("settings.data.none")}</SettingsEmpty>
        ) : (
          <SettingsList label={t("settings.data.list")}>
            {rows.map((row) => (
              <li key={row.id}>
                <SettingsRow
                  title={row.asked}
                  detail={<Facts org={org} row={row} />}
                  wrap
                >
                  <Presses
                    org={org}
                    row={row}
                    busy={!hydrated || busy}
                    prepare={preparing ? undefined : prepare}
                    cancel={() => send(() => cancelOrgExport(org, row.id))}
                  />
                </SettingsRow>
              </li>
            ))}
          </SettingsList>
        )}
        {next && (
          <IntentLink href={next} className={`self-start text-sm ${LINK}`}>
            {t("settings.data.older")}
          </IntentLink>
        )}
      </SettingsSection>
    </SettingsPage>
  );
}

/**
 * Runs `run` once the document has loaded. The page hydrates while it
 * still arrives, and a download begun then stops it arriving.
 */
function onceLoaded(run: () => void) {
  if (document.readyState === "complete") run();
  else window.addEventListener("load", run, { once: true });
}

/** Goes to an address as a press on its link does. */
function follow(href: string) {
  const link = document.createElement("a");
  link.href = href;
  link.click();
}

/** Who asked, how large the file is, and how the download stands. */
function Facts({ org, row }: { org: string; row: ExportRow }) {
  const t = useTranslator();
  const about = [
    row.by && t("settings.data.by", { name: row.by }),
    row.size,
  ].filter(Boolean);
  return (
    <span className="flex flex-col gap-0.5">
      {about.length > 0 && <span>{about.join(" · ")}</span>}
      <span>{stands(t, row)}</span>
      {row.state === "ready" && row.missed > 0 && (
        <span>
          {t(
            row.missed === 1
              ? "settings.data.missedOne"
              : "settings.data.missed",
            { n: row.missed },
          )}{" "}
          <IntentLink
            href={companyDataHref(org, row.id)}
            className={LINK}
            aria-label={t("settings.data.whichOf", { asked: row.asked })}
          >
            {t("settings.data.which")}
          </IntentLink>
        </span>
      )}
    </span>
  );
}

function stands(t: ReturnType<typeof useTranslator>, row: ExportRow): string {
  switch (row.state) {
    case "preparing":
      return t(row.started ? "settings.data.preparing" : "settings.data.waits");
    case "ready":
      return [
        t("settings.data.ready"),
        row.until && t("settings.data.until", { at: row.until }),
        !row.mine && t("settings.data.askerAlone"),
      ]
        .filter(Boolean)
        .join(" · ");
    case "failed":
      return t("settings.data.failed");
    case "canceled":
      return t("settings.data.canceled");
    case "deleted":
      return row.deleted === undefined
        ? t("settings.data.gone")
        : t("settings.data.deleted", { at: row.deleted });
    default:
      return t("settings.data.otherState");
  }
}

/** What may be done with a download as it stands. */
function Presses({
  org,
  row,
  busy,
  prepare,
  cancel,
}: {
  org: string;
  row: ExportRow;
  busy: boolean;
  /** Absent while another is prepared. */
  prepare?: () => void;
  cancel: () => void;
}) {
  const t = useTranslator();
  const named = (label: string) => `${label}: ${row.asked}`;
  if (row.state === "preparing") {
    return (
      <SettingsButton
        disabled={busy}
        onClick={cancel}
        aria-label={named(t("shared.cancel"))}
      >
        {t("shared.cancel")}
      </SettingsButton>
    );
  }
  if (row.state === "failed" && prepare) {
    return (
      <SettingsButton
        disabled={busy}
        onClick={prepare}
        aria-label={named(t("shared.tryAgain"))}
      >
        {t("shared.tryAgain")}
      </SettingsButton>
    );
  }
  if (row.state !== "ready") return null;
  return (
    <div className="flex items-center gap-2">
      {row.mine && (
        <SettingsButton asChild>
          {/* No Link: the router would ask for the file by itself, and
              every request for it is a download. */}
          <a
            href={companyFileHref(org, row.id)}
            onClick={() => rememberPress(org, { act: "download", id: row.id })}
            aria-label={named(t("shared.download"))}
          >
            {t("shared.download")}
          </a>
        </SettingsButton>
      )}
      <ActionDialog
        trigger={
          <SettingsButton
            className="text-danger"
            disabled={busy}
            aria-label={named(t("settings.data.delete"))}
          >
            {t("settings.data.delete")}
          </SettingsButton>
        }
        title={t("settings.data.deleteAsk")}
        description={t("settings.data.deleteLine")}
        action={deleteOrgExport}
        initialState={initialState}
        fields={{ org, id: row.id }}
        confirmLabel={t("settings.data.delete")}
        pendingLabel={t("settings.data.deleting")}
        destructive
        done={(state) => state.status === "ok"}
      />
    </div>
  );
}
