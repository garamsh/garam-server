"use client";

import { useRouter } from "next/navigation";
import { useState } from "react";

import type { MenuInside } from "@garam/design/menu/space-menu.tsx";
import { SettingsProvider } from "@garam/design/settings/env.tsx";
import { SettingsEntries, SettingsFind } from "@garam/design/settings/menu.tsx";
import { findRows, type SettingsRowId } from "@garam/design/settings/rows.ts";
import type { SettingsKey } from "@garam/design/settings/sections.ts";

import { useTranslator } from "@/lib/messages/locale-context";

import { MY_SCREENS } from "../navigation";
import { useOrgShell } from "../org-shell";
import { useSettingsEnv } from "./env";
import { organizationScreens, settingsHref } from "./nav";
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
  "may-do",
]);

/**
 * The menu the settings put in the column's place (ADR-0423), and the
 * dialog that looks through them.
 */
export function useSettingsMenu({
  org,
  current,
  back,
  onNavigate,
}: {
  org: string | null;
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

  const reading = org !== null && shell === undefined;
  const screens: readonly SettingsKey[] = [
    ...MY_SCREENS,
    ...(org === null || shell === undefined
      ? []
      : organizationScreens(shell.role, new Set(shell.hidden))),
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
        </SettingsProvider>
      ),
    },
    find: (
      <SettingsProvider env={env}>
        <SettingsFind
          open={finding}
          onOpenChange={setFinding}
          screens={screens}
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
