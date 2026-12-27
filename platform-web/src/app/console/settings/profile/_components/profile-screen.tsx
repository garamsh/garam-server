"use client";

import {
  SettingsGroup,
  SettingsSection,
} from "@garam/design/settings/frame.tsx";
import { ProfileSettings } from "@garam/design/settings/profile.tsx";
import type { Session, SignInKind } from "@/features/auth";
import { useTranslator } from "@/lib/messages/locale-context";

import { ApiUnreachable } from "../../../_components/api-unreachable";
import { signOut } from "../../../_components/sign-out";
import { ChangePasswordForm } from "./change-password-form";
import { SessionList } from "./session-table";
import { SignInWays } from "./sign-in-ways";

/**
 * The profile as the console draws it: who is signed in and
 * how, their sessions, their password where they have one, and at the end deleting
 * the account. What could not be read is said where it would stand, and
 * the rest stays.
 */
export function ProfileScreen({
  name,
  organizations,
  ways,
  methods,
  sessions,
  hasPassword,
  closing,
}: {
  name?: string;
  organizations?: string[];
  /** How the person signs in; null where garam did not say. */
  ways: SignInKind[] | null;
  /** The site's page the ways are changed on. */
  methods: string;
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
          {ways !== null && <SignInWays kinds={ways} methods={methods} />}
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
