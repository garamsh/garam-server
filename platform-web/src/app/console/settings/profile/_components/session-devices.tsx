"use client";

import {
  type Device,
  ProfileDevices,
} from "@garam/design/settings/devices.tsx";
import { revokeSession } from "@/features/auth/actions";
import type { Session } from "@/features/auth";
import type { Locale } from "@/lib/locale";
import type { Translate } from "@/lib/messages";
import { useLocale, useTranslator } from "@/lib/messages/locale-context";

import { signOut } from "../../../_components/sign-out";
import { useDay } from "../../../_components/use-day";

/** What a session is called in its line and its dialog. */
function sessionName(t: Translate, session: Session): string {
  if (session.kind === "browser") return t("sessions.browser");
  return session.name
    ? t("sessions.cliOn", { name: session.name })
    : t("sessions.cli");
}

async function revoke(session: string) {
  const fields = new FormData();
  fields.set("session", session);
  const state = await revokeSession({ status: "idle" }, fields);
  if (state.status === "error") throw new Error(state.message);
}

function SignedInOn({ at, locale }: { at: string; locale: Locale }) {
  const t = useTranslator();
  return t("sessions.signedInOn", { date: useDay(at, locale) });
}

/** The person's sessions as the profile's devices, each signed out alone. */
export function SessionDevices({ sessions }: { sessions: Session[] }) {
  const t = useTranslator();
  const locale = useLocale();
  const devices: Device[] = sessions.map((session) => {
    const name = sessionName(t, session);
    return {
      id: session.id,
      kind: session.kind === "cli" ? "terminal" : "computer",
      name,
      current: session.current,
      detail: <SignedInOn at={session.createdAt} locale={locale} />,
      askTitle: t("sessions.revokeTitle", { name }),
      ask: t(
        session.current ? "sessions.revokeHere" : "sessions.revokeElsewhere",
      ),
      // This browser leaves as it does from the menu, with what was
      // written saved first.
      signOut: session.current ? signOut : () => revoke(session.id),
    };
  });
  return (
    <ProfileDevices
      devices={devices}
      signOutOthers={async () => {
        for (const session of sessions) {
          if (!session.current) await revoke(session.id);
        }
      }}
    />
  );
}
