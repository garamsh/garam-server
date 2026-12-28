"use client";

import { useRouter } from "next/navigation";
import { useState } from "react";

import { MenuEntry, MenuGroup } from "@garam/design/menu/entry.tsx";
import type { MenuInside } from "@garam/design/menu/space-menu.tsx";
import { SettingsProvider } from "@garam/design/settings/env.tsx";
import { SettingsEntries, SettingsFind } from "@garam/design/settings/menu.tsx";
import { findRows, type SettingsRowId } from "@garam/design/settings/rows.ts";
import type { SettingsKey } from "@garam/design/settings/sections.ts";

import { useTranslator } from "@/lib/messages/locale-context";

import { MY_SCREENS } from "../navigation";
import { ConsoleMark } from "../console-mark";
import { useOrgShell } from "../org-shell";
import type { OrgRole } from "../org-role";
import { useSettingsEnv } from "./env";
import { consoleScreens, organizationScreens, settingsHref } from "./nav";
import { ROW_QUERY } from "./screen";

/** The rows the console draws nothing for: what a PC holds. */
const NOT_DRAWN: ReadonlySet<SettingsRowId> = new Set([
  "disconnect",
  "leave-organization",
  "secrets",
  "updates",
  "daemon",
  "developer",
  "workspace",
  "automations",
  "stop-switch",
  "limits",
  "groups",
]);

/**
 * The menu the settings put in the column's place (ADR-0423), and the
 * dialog that looks through them.
 */
export function useSettingsMenu({
  org,
  role,
  current,
  back,
  onNavigate,
}: {
  org: string | null;
  /** The person's role in it; null where it was not read. */
  role: OrgRole | null;
  /** The screen shown; absent outside the settings. */
  current: SettingsKey | undefined;
  back: string;
  onNavigate?: () => void;
}): { inside: MenuInside; find: React.ReactNode } | undefined {
  const t = useTranslator();
  const env = useSettingsEnv();
  const router = useRouter();
  const shell = useOrgShell(org);
  const [finding, setFinding] = useState(false);
  if (current === undefined) return undefined;

  const hidden = new Set(shell?.hidden);
  // Who manages the organization goes to the console for its screens; a
  // member keeps the products here.
  const managed = org === null ? [] : consoleScreens(role, hidden);
  const member =
    org !== null && shell !== undefined
      ? organizationScreens(role, hidden)
      : [];
  const reading = org !== null && shell === undefined && managed.length === 0;
  const screens: readonly SettingsKey[] = [
    ...MY_SCREENS,
    ...(managed.length > 0 ? [] : member),
  ];
  // Looking through the settings reaches the console's screens too.
  const found: readonly SettingsKey[] = [
    ...MY_SCREENS,
    ...(managed.length > 0 ? managed : member),
  ];
  return {
    inside: {
      title: t("prefs.title"),
      back: { href: back, onSelect: onNavigate },
      find: { label: t("prefs.find"), run: () => setFinding(true) },
      content: (
        <SettingsProvider env={env}>
          <SettingsEntries
            screens={screens}
            current={current}
            reading={reading}
            to={(key) => ({
              href: settingsHref(key, org),
              onSelect: onNavigate,
            })}
          />
          {org !== null && managed.length > 0 && (
            <MenuGroup label={t("prefs.organization")}>
              <MenuEntry
                href={settingsHref(managed[0], org)}
                onSelect={onNavigate}
                icon={ConsoleMark}
                label={t("shell.console")}
              />
            </MenuGroup>
          )}
        </SettingsProvider>
      ),
    },
    find: (
      <SettingsProvider env={env}>
        <SettingsFind
          open={finding}
          onOpenChange={setFinding}
          screens={found}
          rows={findRows(t, (row) => !NOT_DRAWN.has(row))}
          pick={(screen, row) => {
            onNavigate?.();
            const to = settingsHref(screen, org);
            router.push(row ? `${to}?${ROW_QUERY}=${row}` : to);
          }}
        />
      </SettingsProvider>
    ),
  };
}
