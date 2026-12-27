"use client";

import { useState } from "react";

import {
  SettingsButton,
  SettingsGroup,
  SettingsPage,
  SettingsRow,
  SettingsSection,
} from "@garam/design/settings/frame.tsx";
import type { Session } from "@/features/auth";
import { useTranslator } from "@/lib/messages/locale-context";

import { ApiUnreachable } from "../../../_components/api-unreachable";
import { ChangePasswordForm } from "./change-password-form";
import { DeviceList } from "./session-table";

/** The account's password, its form shown once asked for. */
function PasswordRow() {
  const t = useTranslator();
  const [open, setOpen] = useState(false);
  return (
    <SettingsSection title={t("console.signInMethods")}>
      <SettingsGroup label={t("console.signInMethods")}>
        <SettingsRow title={t("console.password.row")}>
          <SettingsButton
            type="button"
            aria-expanded={open}
            onClick={() => setOpen(!open)}
          >
            {t(open ? "console.password.close" : "console.password.title")}
          </SettingsButton>
        </SettingsRow>
        {open && (
          <div className="px-4.5 py-4">
            <ChangePasswordForm />
          </div>
        )}
      </SettingsGroup>
    </SettingsSection>
  );
}

/**
 * The profile as the console draws it: who is signed in, how they sign
 * in where that is a password, the devices signed in, and at the end
 * deleting the account. What could not be read is said where it would
 * stand, and the rest stays.
 */
export function ProfileScreen({
  name,
  organizations,
  sessions,
  hasPassword,
  closing,
}: {
  name?: string;
  organizations?: string[];
  /** Null where garam did not answer them. */
  sessions: Session[] | null;
  hasPassword: boolean;
  closing: React.ReactNode;
}) {
  const t = useTranslator();
  return (
    <SettingsPage title={t("prefs.profile")}>
      <SettingsSection title={t("console.account")}>
        <SettingsGroup label={t("console.account")}>
          <SettingsRow
            id="name"
            title={t("prefs.name")}
            detail={name ?? t("prefs.nameUnreadable")}
            wrap
          />
          {organizations?.length ? (
            <SettingsRow
              id="organizations"
              title={t("prefs.organizations")}
              detail={organizations.join(", ")}
              wrap
            />
          ) : null}
        </SettingsGroup>
      </SettingsSection>
      {hasPassword && <PasswordRow />}
      {sessions === null && (
        <ApiUnreachable subject={t("console.sessions.subject")} />
      )}
      <DeviceList sessions={sessions} />
      {closing}
    </SettingsPage>
  );
}
