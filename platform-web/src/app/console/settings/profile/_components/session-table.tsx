"use client";

import { ChevronRight, Laptop, Terminal } from "lucide-react";
import { useState, useSyncExternalStore } from "react";

import { Time } from "@/components/time";
import {
  SettingsButton,
  SettingsGroup,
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
import { signOut } from "../../../_components/sign-out";
import { deviceWords } from "./device-name";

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
          aria-label={t("sessions.revokeLabel", { name })}
        >
          {t("sessions.revoke")}
        </SettingsButton>
      }
      title={t("sessions.revokeTitle", { name })}
      description={<p>{t("sessions.revokeElsewhere")}</p>}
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

/** When a session signed in, said around the time itself. */
function SignedIn({ at }: { at: string }) {
  const t = useTranslator();
  const [before, after] = t("sessions.signedIn", { when: "\u0000" }).split(
    "\u0000",
  );
  return (
    <>
      {before}
      <Time value={at} />
      {after}
    </>
  );
}

const unchanging = () => () => {};

/** This browser and its system, known to the browser alone. */
function useThisDevice(): string | undefined {
  const t = useTranslator();
  const agent = useSyncExternalStore(
    unchanging,
    () => navigator.userAgent,
    () => "",
  );
  const words = deviceWords(agent);
  return words
    ? t("sessions.thisDeviceName", {
        browser: t(words.browser),
        os: t(words.os),
      })
    : undefined;
}

/**
 * The devices signed in: this one first, and the others folded behind
 * their number, newest sign-in first. Signing this one out signs the
 * console out. `sessions` is null where garam did not answer them, and
 * this device is then the only one said.
 */
export function DeviceList({ sessions }: { sessions: Session[] | null }) {
  const t = useTranslator();
  const here = useThisDevice();
  const [open, setOpen] = useState(false);
  const others = sessions?.filter((session) => !session.current) ?? [];
  return (
    <SettingsSection title={t("sessions.table")}>
      <SettingsGroup label={t("sessions.table")}>
        <SettingsRow
          id="sign-out"
          leading={
            <SettingsTile>
              <Laptop />
            </SettingsTile>
          }
          title={t("sessions.current")}
          detail={here}
          wrap
        >
          <SettingsButton
            type="button"
            aria-label={t("sessions.revokeLabelCurrent")}
            onClick={() => void signOut()}
          >
            {t("sessions.revoke")}
          </SettingsButton>
        </SettingsRow>
        {others.length > 0 && (
          <div>
            <button
              type="button"
              aria-expanded={open}
              onClick={() => setOpen(!open)}
              className="flex min-h-12 w-full cursor-pointer items-center gap-2 px-4 py-2 text-left text-sm font-semibold outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset"
            >
              {t("sessions.others")}
              <span className="font-normal text-muted-foreground">
                {others.length}
              </span>
              <ChevronRight
                aria-hidden
                className={
                  open
                    ? "ml-auto size-4 rotate-90 text-muted-foreground"
                    : "ml-auto size-4 text-muted-foreground"
                }
              />
            </button>
            {open && (
              <ul aria-label={t("sessions.others")}>
                {others.map((session) => (
                  <li key={session.id} className="border-t">
                    <SettingsRow
                      leading={
                        <SettingsTile>
                          {session.kind === "cli" ? <Terminal /> : <Laptop />}
                        </SettingsTile>
                      }
                      title={sessionName(t, session)}
                      detail={<SignedIn at={session.createdAt} />}
                      wrap
                    >
                      <RevokeButton session={session} />
                    </SettingsRow>
                  </li>
                ))}
              </ul>
            )}
          </div>
        )}
      </SettingsGroup>
    </SettingsSection>
  );
}
