"use client";

import { ClosingSection } from "@garam/design/settings/closing.tsx";
import {
  SettingsButton,
  SettingsGroup,
  SettingsRow,
  SettingsSection,
} from "@garam/design/settings/frame.tsx";
import { GeneralSettings } from "@garam/design/settings/general.tsx";
import { setOrgErrands, updateOrg } from "@/features/orgs/actions";
import { companyDataHref } from "@/lib/company-data-address";
import { useTranslator } from "@/lib/messages/locale-context";
import { staffAccessHref } from "@/lib/staff-access-address";

import { IntentLink } from "../../../../_components/intent-link";
import { BotReach } from "./bot-reach";

/**
 * The organization's General as the console draws it: its name, its
 * address, whether members may hand tasks to their bots, where those
 * bots may go, its data as a file, what garam's staff may read, and
 * deleting it (`deletion`, its own dialog).
 */
export function GeneralScreen({
  org,
  name,
  mayRename,
  errands,
  reach,
  data = false,
  staff = false,
  deletion,
}: {
  org: string;
  name: string;
  /** False where garam denies the caller changing the organization. */
  mayRename: boolean;
  /** Absent from a garam that gives no errands. */
  errands?: boolean;
  /** Absent from a garam that has no such setting. */
  reach?: { internet: "open" | "listed"; hosts: string[]; bots: number | null };
  /** Whether the person may download the company's data, as an owner may. */
  data?: boolean;
  /** Whether the person may let garam's staff read, as an owner may. */
  staff?: boolean;
  deletion?: React.ReactNode;
}) {
  const t = useTranslator();

  async function rename(next: string) {
    const fields = new FormData();
    fields.set("org", org);
    fields.set("name", next);
    const state = await updateOrg({ status: "idle" }, fields);
    if (state.status === "error") throw new Error(state.message);
  }

  async function chooseErrands(on: boolean) {
    const state = await setOrgErrands(org, on);
    if (state.status === "error") throw new Error(state.message);
  }

  return (
    <div data-console-general="">
      <GeneralSettings
        name={name}
        rename={mayRename ? rename : undefined}
        address={org}
        copy={(text) => navigator.clipboard.writeText(text)}
        errands={
          mayRename && errands !== undefined
            ? { on: errands, choose: chooseErrands }
            : undefined
        }
      >
        {mayRename && reach && <BotReach org={org} {...reach} />}
        {data && (
          <SettingsSection id="company-data" title={t("settings.data.title")}>
            <SettingsGroup>
              <SettingsRow title={t("settings.data.line")}>
                <SettingsButton asChild>
                  <IntentLink
                    href={companyDataHref(org)}
                    aria-label={t("settings.data.openNamed")}
                  >
                    {t("settings.data.open")}
                  </IntentLink>
                </SettingsButton>
              </SettingsRow>
            </SettingsGroup>
          </SettingsSection>
        )}
        {staff && (
          <SettingsSection id="staff-access" title={t("settings.staff.title")}>
            <SettingsGroup>
              <SettingsRow title={t("settings.staff.line")}>
                <SettingsButton asChild>
                  <IntentLink
                    href={staffAccessHref(org)}
                    aria-label={t("settings.staff.openNamed")}
                  >
                    {t("settings.staff.open")}
                  </IntentLink>
                </SettingsButton>
              </SettingsRow>
            </SettingsGroup>
          </SettingsSection>
        )}
        {deletion && (
          <ClosingSection
            title={t("settings.delete.button")}
            name={t("settings.delete.row", { name })}
            detail={t("settings.delete.line")}
            action={t("settings.delete.short")}
            more={deletion}
          />
        )}
      </GeneralSettings>
    </div>
  );
}
