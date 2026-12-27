"use client";

import {
  SettingsButton,
  SettingsList,
  SettingsRow,
  SettingsSection,
} from "@garam/design/settings/frame.tsx";
import type { SignInKind } from "@/features/auth";
import { useTranslator } from "@/lib/messages/locale-context";

import { WayIcon } from "../../../_components/way-icon";
import { wayName } from "../../../_components/way-name";

/**
 * How the person signs in (garam ADR-0462). The ways are changed on the
 * site, at `methods`, on the host one signs in on.
 */
export function SignInWays({
  kinds,
  methods,
}: {
  kinds: SignInKind[];
  methods: string;
}) {
  const t = useTranslator();
  return (
    <SettingsSection
      title={t("shell.ways.title")}
      action={
        <SettingsButton asChild>
          <a href={methods}>{t("shell.ways.change")}</a>
        </SettingsButton>
      }
    >
      <SettingsList label={t("shell.ways.title")}>
        {kinds.map((kind) => (
          <li key={kind}>
            <SettingsRow
              leading={
                <span className="grid h-6 w-9 shrink-0 place-items-center">
                  <WayIcon kind={kind} />
                </span>
              }
              title={t(wayName(kind) ?? "shell.ways.other")}
            />
          </li>
        ))}
      </SettingsList>
    </SettingsSection>
  );
}
