import type { Metadata } from "next";

import { env } from "@/env";
import {
  DELETE_ACCOUNT_PATH,
  getSession,
  listMySessions,
  listMySignIns,
  listProviders,
  lookupMyDeletion,
  signedInJustNow,
  type Session,
} from "@/features/auth";
import { listOrgs } from "@/features/orgs";
import { GaramUnreachableError } from "@/lib/garam";
import { slugFromGrn } from "@/lib/grn";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { signInAgainPath } from "@/lib/sign-in-path";
import { siteUrl } from "@/lib/site-url";
import { SIGN_IN_METHODS_PATH } from "@garam/platform-sdk-ts/return-path";

import { SettingsScreen } from "../../_components/settings/screen";
import {
  DeleteAccount,
  type Deleting,
} from "../../_components/account/delete-account";
import { ProfileScreen } from "./_components/profile-screen";

export async function generateMetadata(): Promise<Metadata> {
  return {
    title: `${translator(await readLocale())("prefs.profile")} — garam`,
  };
}

type Props = {
  searchParams: Promise<Record<string, string | string[] | undefined>>;
};

/** The organizations the person is in, or null where garam did not answer. */
async function readOrgs() {
  try {
    return await listOrgs();
  } catch (error) {
    if (error instanceof GaramUnreachableError) return null;
    throw error;
  }
}

/**
 * What the dialog says, or null where it does not open: the person did
 * not just sign in, or garam did not answer.
 */
async function readDeleting(
  sessions: Session[],
  orgs: ReturnType<typeof readOrgs>,
): Promise<Deleting | null> {
  if (!signedInJustNow(sessions)) return null;
  const [deletion, list] = await Promise.all([lookupMyDeletion(), orgs]);
  if (deletion === null) return null;
  const { nickname, handOver, connections, appleByHand } = deletion;
  // Unread, so what it would cost somebody in one is said.
  const inOrg = list === null || list.length > 0;
  return { nickname, handOver, connections, appleByHand, inOrg };
}

/**
 * The signed-in person's own screen: their name and organizations, how
 * they sign in, their sessions, browser and CLI (ADR-0120), newest first, the one this page
 * was opened on marked, their password where they have one (ADR-0378),
 * and deleting the account (garam ADR-0420), whose dialog is open where
 * the person comes back from signing in for it. Where that is off, whoever
 * came for it, as the desktop sends them, is told so.
 */
export default async function ProfilePage({ searchParams }: Props) {
  const asked = (await searchParams).delete === "1";
  const t = translator(await readLocale());
  const orgs = readOrgs();
  const [read, session, ways, providers, list] = await Promise.all([
    listMySessions(),
    getSession(),
    listMySignIns(),
    listProviders(),
    orgs,
  ]);
  const user = session.status === "signed-in" ? session.user : undefined;
  const sessions = read.status === "unreachable" ? null : read.data;
  return (
    <SettingsScreen>
      <ProfileScreen
        name={user?.nickname}
        organizations={list?.map((org) => ({
          // The switcher tints by the slug.
          id: slugFromGrn(org.grn),
          name: org.name,
          role: org.role,
        }))}
        ways={ways}
        providers={providers}
        methods={siteUrl(SIGN_IN_METHODS_PATH)}
        sessions={sessions}
        hasPassword={user?.hasPassword === true}
        shown={user?.grn}
        photo={user?.photo}
        photoUploads={user?.photoUploads === true}
        closing={
          env.GARAM_ACCOUNT_DELETION
            ? sessions &&
              user && (
                <DeleteAccount
                  shown={user.grn}
                  signIn={signInAgainPath(DELETE_ACCOUNT_PATH)}
                  deleting={asked ? await readDeleting(sessions, orgs) : null}
                />
              )
            : asked && (
                <p className="border-t pt-6">
                  {t("console.deletion.unavailable")}
                </p>
              )
        }
      />
    </SettingsScreen>
  );
}
