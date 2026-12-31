"use client";

import { ClosingSection } from "@garam/design/settings/closing.tsx";
import { GeneralSettings } from "@garam/design/settings/general.tsx";
import { setOrgErrands, updateOrg } from "@/features/orgs/actions";
import { useTranslator } from "@/lib/messages/locale-context";

import { BotReach } from "./bot-reach";

/**
 * The organization's General as the console draws it: its name, its
 * address, whether members may hand tasks to their bots, where those
 * bots may go, and deleting it (`deletion`, its own dialog).
 */
export function GeneralScreen({
  org,
  name,
  mayRename,
  errands,
  reach,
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
