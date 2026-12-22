import type { Metadata } from "next";

import { getSession, listMySessions } from "@/features/auth";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

import { ApiUnreachable } from "../_components/api-unreachable";
import { Section } from "../_components/section";
import { ListPage } from "../_components/templates/list-page";
import { ChangePasswordForm } from "./_components/change-password-form";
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

/**
 * The signed-in person's sessions, browser and CLI (ADR-0120), newest
 * first, the one this page was opened on marked. Each is revoked from
 * its row; revoking this one signs this browser out. An account that
 * has a password changes it here too (ADR-0378).
 */
export default async function SessionsPage() {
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
    </ListPage>
  );
}
