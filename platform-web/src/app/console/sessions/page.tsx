import type { Metadata } from "next";

import { env } from "@/env";
import {
  DELETE_ACCOUNT_PATH,
  getSession,
  listMySessions,
  lookupMyDeletion,
  signedInJustNow,
  type Session,
} from "@/features/auth";
import { listOrgs } from "@/features/orgs";
import { GaramUnreachableError } from "@/lib/garam";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { signInAgainPath } from "@/lib/sign-in-path";

import { ApiUnreachable } from "../_components/api-unreachable";
import { Section } from "../_components/section";
import { ListPage } from "../_components/templates/list-page";
import { ChangePasswordForm } from "./_components/change-password-form";
import { DeleteAccount, type Deleting } from "./_components/delete-account";
import { SessionTable } from "./_components/session-table";

/**
 * Head metadata for the sessions route; Next.js reads it by name. The
 * page's name is read from the catalogue, so the metadata is generated
 * per request rather than exported whole (ADR-0256).
 */
export async function generateMetadata(): Promise<Metadata> {
  return {
    title: translator(await readLocale())("console.sessions.pageTitle"),
  };
}

type Props = {
  searchParams: Promise<Record<string, string | string[] | undefined>>;
};

/**
 * What the dialog says, or null where it does not open: the person did
 * not just sign in, or garam did not answer.
 */
async function readDeleting(sessions: Session[]): Promise<Deleting | null> {
  if (!signedInJustNow(sessions)) return null;
  const [deletion, inOrg] = await Promise.all([
    lookupMyDeletion(),
    listOrgs().then(
      (orgs) => orgs.length > 0,
      // Unread, so what it would cost somebody in one is said.
      (error: unknown) => {
        if (error instanceof GaramUnreachableError) return true;
        throw error;
      },
    ),
  ]);
  if (deletion === null) return null;
  const { nickname, handOver, connections } = deletion;
  return { nickname, handOver, connections, inOrg };
}

/**
 * The signed-in person's sessions, browser and CLI (ADR-0120), newest
 * first, the one this page was opened on marked. Each is revoked from
 * its row; revoking this one signs this browser out. An account that
 * has a password changes it here too (ADR-0378), and the page ends with
 * deleting the account (garam ADR-0420), whose dialog is open where the
 * person comes back from signing in for it. Where that is off, whoever
 * came for it, as the desktop sends them, is told so.
 */
export default async function SessionsPage({ searchParams }: Props) {
  const asked = (await searchParams).delete === "1";
  const t = translator(await readLocale());
  const [read, session] = await Promise.all([listMySessions(), getSession()]);
  const hasPassword =
    session.status === "signed-in" && session.user.hasPassword === true;
  if (read.status === "unreachable") {
    return (
      <ListPage title={t("nav.sessions")}>
        <ApiUnreachable subject={t("console.sessions.subject")} />
      </ListPage>
    );
  }
  return (
    <ListPage title={t("nav.sessions")} count={read.data.length}>
      <SessionTable sessions={read.data} />
      {hasPassword && (
        <Section title={t("console.password.title")} region>
          <ChangePasswordForm />
        </Section>
      )}
      {env.GARAM_ACCOUNT_DELETION ? (
        <DeleteAccount
          signIn={signInAgainPath(DELETE_ACCOUNT_PATH)}
          deleting={asked ? await readDeleting(read.data) : null}
        />
      ) : (
        asked && (
          <p className="border-t pt-6">{t("console.deletion.unavailable")}</p>
        )
      )}
    </ListPage>
  );
}
