"use client";

import { startTransition } from "react";

import {
  SettingsGroup,
  SettingsSection,
} from "@garam/design/settings/frame.tsx";
import { ProfileSettings } from "@garam/design/settings/profile.tsx";
import type { Session } from "@/features/auth";
import { logOut } from "@/features/auth/actions";
import { dropUnsent } from "@/features/orgs/actions";
import { useTranslator } from "@/lib/messages/locale-context";

import { ApiUnreachable } from "../../../_components/api-unreachable";
import { dropPorts } from "../../../_components/cowork/ports";
import { sendWaitingActs } from "../../../_components/undo-toast";
import { ChangePasswordForm } from "./change-password-form";
import { SessionList } from "./session-table";

// What the person had not kept leaves with them.
function signOut() {
  sendWaitingActs();
  dropPorts();
  dropUnsent();
  startTransition(logOut);
}

/**
 * The profile as the console draws it: who is signed in, their
 * sessions, their password where they have one, and at the end deleting
 * the account. What could not be read is said where it would stand, and
 * the rest stays.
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
    <ProfileSettings
      account={{ signedIn: true, name, organizations, signOut }}
      devices={
        <>
          {sessions === null ? (
            <ApiUnreachable subject={t("console.sessions.subject")} />
          ) : (
            <SessionList sessions={sessions} />
          )}
          {hasPassword && (
            <SettingsSection title={t("console.password.title")}>
              <SettingsGroup>
                <div className="px-4.5 py-4">
                  <ChangePasswordForm />
                </div>
              </SettingsGroup>
            </SettingsSection>
          )}
        </>
      }
      closing={closing}
    />
  );
}
