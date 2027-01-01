"use client";

import { useEffect, useRef, useState } from "react";

import {
  SettingsButton,
  SettingsEmpty,
  SettingsFailure,
  SettingsGroup,
  SettingsList,
  SettingsPage,
  SettingsRow,
  SettingsSection,
} from "@garam/design/settings/frame.tsx";
import type { StaffGrant } from "@/features/orgs";
import {
  endStaffAccess,
  type EndStaffAccessState,
} from "@/features/orgs/actions";
import { useAddressValue, writeAddress } from "@/hooks/use-address";
import { useHydrated } from "@/hooks/use-hydrated";
import { useTranslator } from "@/lib/messages/locale-context";
import { RESUME_QUERY } from "@/lib/staff-access-address";

import { ActionDialog } from "../../../../../_components/action-dialog";
import { IntentLink } from "../../../../../_components/intent-link";
import { AllowDialog } from "./allow-dialog";
import {
  draftOf,
  EMPTY,
  takeDraft,
  thingsOf,
  type Draft,
  type Thing,
} from "./draft";
import { taskName, thingOpens } from "./words";

/** A grant that runs, its end in words. */
export type GrantRow = { grant: StaffGrant; until: string };

/** One thing garam's staff read, in words. */
export type ReadRow = {
  id: string;
  what: string;
  listed?: number;
  who: string;
  when: string;
};

const initialState: EndStaffAccessState = { status: "idle" };

/**
 * What garam's staff may read and until when, and what they read, in
 * the words of garam ADR-0484 decision 10. Allowing and changing ask for
 * a new sign-in, after which the page shows what was chosen again.
 */
export function StaffAccess({
  org,
  me,
  grants,
  things,
  reads,
  older,
  failure,
}: {
  org: string;
  me: string;
  grants: readonly GrantRow[];
  /** The teams and projects there are; null where they could not be read. */
  things: readonly Thing[] | null;
  reads: readonly ReadRow[];
  /** Where what was read before is. */
  older?: string;
  /** Why what was read cannot be shown. */
  failure?: string;
}) {
  const t = useTranslator();
  const hydrated = useHydrated();
  const [draft, setDraft] = useState<Draft>();
  const pressed = useRef<HTMLElement>(null);

  // What was chosen before a sign-in is shown again, to be allowed by
  // another press. It waits out the hydration: until then the router
  // would write the address it opened with back.
  const resumed = useAddressValue(RESUME_QUERY) !== null;
  useEffect(() => {
    if (!hydrated || !resumed) return;
    writeAddress({ [RESUME_QUERY]: null }, "replace");
    const kept = takeDraft(org, me);
    // eslint-disable-next-line react-hooks/set-state-in-effect -- the store is the browser's, read once
    if (kept) setDraft(kept);
  }, [hydrated, me, org, resumed]);

  const choose = (from: Draft, button: HTMLElement) => {
    pressed.current = button;
    setDraft(from);
  };
  return (
    <SettingsPage title={t("settings.staff.title")}>
      <div className="flex max-w-prose flex-col gap-2 text-sm">
        <p>{t("settings.staff.rule")}</p>
        <p>{t("settings.staff.seen")}</p>
      </div>
      <SettingsSection title={t("settings.staff.now")}>
        {grants.length === 0 ? (
          <SettingsGroup>
            <SettingsRow title={t("settings.staff.notAllowed")}>
              <SettingsButton
                disabled={!hydrated}
                onClick={(event) => choose(EMPTY, event.currentTarget)}
              >
                {t("settings.staff.allow")}
              </SettingsButton>
            </SettingsRow>
          </SettingsGroup>
        ) : (
          <SettingsList label={t("settings.staff.now")}>
            {grants.map(({ grant, until }) => (
              <li key={grant.id}>
                <SettingsRow
                  title={t(
                    grant.state === "active"
                      ? "settings.staff.until"
                      : "settings.staff.otherState",
                    { at: until },
                  )}
                  detail={<Opened grant={grant} />}
                  wrap
                >
                  <div className="flex items-center gap-2">
                    <SettingsButton
                      disabled={!hydrated}
                      onClick={(event) =>
                        choose(draftOf(grant), event.currentTarget)
                      }
                    >
                      {t("settings.staff.change")}
                    </SettingsButton>
                    <ActionDialog
                      trigger={
                        <SettingsButton
                          className="text-danger"
                          disabled={!hydrated}
                        >
                          {t("settings.staff.end")}
                        </SettingsButton>
                      }
                      title={t("settings.staff.endAsk")}
                      description={t("settings.staff.endLine")}
                      action={endStaffAccess}
                      initialState={initialState}
                      fields={{ org, id: grant.id }}
                      confirmLabel={t("settings.staff.end")}
                      pendingLabel={t("settings.staff.ending")}
                      destructive
                      done={(state) => state.status === "ok"}
                    />
                  </div>
                </SettingsRow>
              </li>
            ))}
          </SettingsList>
        )}
      </SettingsSection>
      <SettingsSection title={t("settings.staff.read")}>
        {failure !== undefined ? (
          <SettingsFailure>{failure}</SettingsFailure>
        ) : reads.length === 0 ? (
          <SettingsEmpty>{t("settings.staff.readNone")}</SettingsEmpty>
        ) : (
          <SettingsList label={t("settings.staff.read")}>
            {reads.map((read) => (
              <li key={read.id}>
                <SettingsRow
                  title={read.what}
                  detail={[
                    read.who,
                    read.when,
                    read.listed !== undefined &&
                      t("settings.staff.listed", { n: read.listed }),
                  ]
                    .filter(Boolean)
                    .join(" · ")}
                  wrap
                />
              </li>
            ))}
          </SettingsList>
        )}
        {older && (
          <IntentLink
            href={older}
            className="self-start text-sm underline underline-offset-4"
          >
            {t("settings.staff.older")}
          </IntentLink>
        )}
      </SettingsSection>
      {draft && (
        <AllowDialog
          org={org}
          me={me}
          things={things}
          from={draft}
          close={() => setDraft(undefined)}
          returnFocus={pressed}
        />
      )}
    </SettingsPage>
  );
}

/** What a grant opens, why, and who allowed it. */
function Opened({ grant }: { grant: StaffGrant }) {
  const t = useTranslator();
  const lines = [
    ...thingsOf(grant).map((thing) => thingOpens(t, thing)),
    ...(grant.tasks ?? []).map((task) =>
      t("settings.staff.task", { title: taskName(t, task) }),
    ),
    grant.reason && t("settings.staff.reasonIs", { reason: grant.reason }),
    grant.allowedBy?.name &&
      t("settings.staff.by", { name: grant.allowedBy.name }),
  ].filter(Boolean);
  return (
    <span className="flex flex-col gap-0.5">
      {lines.map((line, at) => (
        <span key={at}>{line}</span>
      ))}
    </span>
  );
}
