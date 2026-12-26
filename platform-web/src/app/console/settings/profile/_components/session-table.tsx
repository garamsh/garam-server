"use client";

import { Laptop, Terminal } from "lucide-react";

import { Time } from "@/components/time";
import { Badge } from "@garam/design/ui/badge";
import {
  SettingsButton,
  SettingsEmpty,
  SettingsList,
  SettingsRow,
  SettingsSection,
  SettingsTile,
} from "@garam/design/settings/frame.tsx";
import {
  revokeSession,
  type RevokeSessionState,
} from "@/features/auth/actions";
import type { Session } from "@/features/auth";

import type { Translate } from "@/lib/messages";
import { useTranslator } from "@/lib/messages/locale-context";

import { ActionDialog } from "../../../_components/action-dialog";

const initialState: RevokeSessionState = { status: "idle" };

/** What a session is called in its row and its dialog. */
function sessionName(t: Translate, session: Session): string {
  if (session.kind === "browser") return t("sessions.browser");
  return session.name
    ? t("sessions.cliOn", { name: session.name })
    : t("sessions.cli");
}

function RevokeButton({ session }: { session: Session }) {
  const t = useTranslator();
  const name = sessionName(t, session);
  return (
    <ActionDialog<RevokeSessionState>
      trigger={
        <SettingsButton
          type="button"
          aria-label={t(
            session.current
              ? "sessions.revokeLabelCurrent"
              : "sessions.revokeLabel",
            { name },
          )}
        >
          {t("sessions.revoke")}
        </SettingsButton>
      }
      title={t("sessions.revokeTitle", { name })}
      description={
        <p>
          {session.current
            ? t("sessions.revokeHere")
            : t("sessions.revokeElsewhere")}
        </p>
      }
      action={revokeSession}
      initialState={initialState}
      fields={{ session: session.id }}
      confirmLabel={t("sessions.revokeConfirm")}
      pendingLabel={t("sessions.revoking")}
      destructive
      done={(state) => state.status === "revoked"}
    />
  );
}

/** The person's sessions, the current one marked, each revocable. */
export function SessionList({ sessions }: { sessions: Session[] }) {
  const t = useTranslator();
  return (
    <SettingsSection title={t("nav.sessions")} count={sessions.length}>
      {sessions.length === 0 ? (
        <SettingsEmpty>{t("sessions.empty")}</SettingsEmpty>
      ) : (
        <SettingsList label={t("sessions.table")}>
          {sessions.map((session) => (
            <li key={session.id}>
              <SettingsRow
                leading={
                  <SettingsTile>
                    {session.kind === "cli" ? <Terminal /> : <Laptop />}
                  </SettingsTile>
                }
                title={
                  <>
                    {sessionName(t, session)}
                    {session.current && (
                      <Badge variant="outline">{t("sessions.current")}</Badge>
                    )}
                  </>
                }
                detail={
                  <>
                    {t("sessions.col.created")}{" "}
                    <Time value={session.createdAt} /> ·{" "}
                    {t("sessions.col.expires")}{" "}
                    <Time value={session.expiresAt} />
                  </>
                }
                wrap
              >
                <RevokeButton session={session} />
              </SettingsRow>
            </li>
          ))}
        </SettingsList>
      )}
    </SettingsSection>
  );
}
