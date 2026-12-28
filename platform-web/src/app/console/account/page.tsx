import type { Metadata } from "next";

import { env } from "@/env";
import {
  getSession,
  listMySessions,
  listMySignIns,
  listProviders,
  lookupMyDeletion,
  signedInJustNow,
  type Session,
} from "@/features/auth";
import { listOrgs } from "@/features/orgs";
import { accountPath, appAccountOf } from "@/lib/account-path";
import { GaramUnreachableError } from "@/lib/garam";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { signInAgainPath } from "@/lib/sign-in-path";
import { siteUrl } from "@/lib/site-url";
import { SIGN_IN_METHODS_PATH } from "@garam/platform-sdk-ts/return-path";

import {
  DeleteAccount,
  type Deleting,
} from "../_components/account/delete-account";
import { ApiUnreachable } from "../_components/api-unreachable";
import { PageHeader } from "../_components/page-header";
import { SettingsScreen } from "../_components/settings/screen";
import { AccountScreen } from "./_components/account-screen";

export async function generateMetadata(): Promise<Metadata> {
  return {
    title: `${translator(await readLocale())("console.account.title")} — garam`,
  };
}

type Props = {
  searchParams: Promise<Record<string, string | string[] | undefined>>;
};

/** Whether the person is in an organization; unread counts as in one. */
async function inOrganization(): Promise<boolean> {
  try {
    return (await listOrgs()).length > 0;
  } catch (error) {
    if (error instanceof GaramUnreachableError) return true;
    throw error;
  }
}

/**
 * What the dialog says, or null where it does not open: the person did
 * not just sign in, or garam did not answer.
 */
async function readDeleting(sessions: Session[]): Promise<Deleting | null> {
  if (!signedInJustNow(sessions)) return null;
  const [deletion, inOrg] = await Promise.all([
    lookupMyDeletion(),
    inOrganization(),
  ]);
  if (deletion === null) return null;
  const { nickname, handOver, connections, appleByHand } = deletion;
  return { nickname, handOver, connections, appleByHand, inOrg };
}

/**
 * The signed-in person's account (garam ADR-0476 decision 2): how they
 * sign in, their password where they have one, and deleting the
 * account. The app opens it with `?account=`, its own user; where this
 * browser is signed in as another, the screen says so and offers only
 * signing in again, so nothing is changed on the wrong account.
 */
export default async function AccountPage({ searchParams }: Props) {
  const params = await searchParams;
  const app = appAccountOf(params.account);
  const t = translator(await readLocale());
  const [session, read, ways, providers] = await Promise.all([
    getSession(),
    listMySessions(),
    listMySignIns(),
    listProviders(),
  ]);
  if (session.status !== "signed-in") {
    return (
      <SettingsScreen>
        <div className="flex flex-col gap-6">
          <PageHeader title={t("console.account.title")} />
          <ApiUnreachable subject={t("console.account.title")} />
        </div>
      </SettingsScreen>
    );
  }
  const { user } = session;
  const other = app !== null && app !== user.grn;
  const asked = params.delete === "1";
  const sessions = read.status === "unreachable" ? null : read.data;
  return (
    <SettingsScreen>
      <div className="flex flex-col gap-6">
        <PageHeader title={t("console.account.title")} />
        <AccountScreen
          other={
            other
              ? {
                  name: user.nickname,
                  signIn: signInAgainPath(accountPath(app)),
                }
              : undefined
          }
          shown={user.grn}
          app={app}
          ways={ways}
          providers={providers}
          methods={siteUrl(SIGN_IN_METHODS_PATH)}
          hasPassword={user.hasPassword === true}
          closing={
            env.GARAM_ACCOUNT_DELETION ? (
              sessions === null ? (
                <ApiUnreachable subject={t("console.sessions.subject")} />
              ) : (
                <DeleteAccount
                  shown={user.grn}
                  signIn={signInAgainPath(accountPath(app, { deleting: true }))}
                  deleting={
                    asked && !other ? await readDeleting(sessions) : null
                  }
                  fields={{
                    screen: "account",
                    ...(app !== null && { account: app }),
                  }}
                  blocked={other}
                />
              )
            ) : (
              asked && (
                <p className="border-t pt-6">
                  {t("console.deletion.unavailable")}
                </p>
              )
            )
          }
        />
      </div>
    </SettingsScreen>
  );
}
