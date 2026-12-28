import { cookies } from "next/headers";

import { getSession } from "@/features/auth";
import { CHANGES_CLOSED_COOKIE, closedChanges } from "@/lib/sign-in-changes";
import { siteUrl } from "@/lib/site-url";
import { SIGN_IN_METHODS_PATH } from "@garam/platform-sdk-ts/return-path";

import { SignInNotice } from "./sign-in-notice";

/**
 * Tells the signed-in person that a way to sign in was added to their
 * account or taken off it (garam ADR-0462 decision 16), for as long as
 * garam names the change, unless this browser closed its notice. What
 * could not be read is told on the next page.
 */
export async function SignInLine() {
  const [jar, session] = await Promise.all([
    cookies(),
    getSession().catch(() => null),
  ]);
  if (session?.status !== "signed-in") return null;
  const changes = session.user.signInChanges ?? [];
  if (changes.length === 0) return null;
  return (
    <SignInNotice
      account={session.user.grn}
      changes={changes}
      closed={closedChanges(jar.get(CHANGES_CLOSED_COOKIE)?.value)}
      methods={siteUrl(SIGN_IN_METHODS_PATH)}
    />
  );
}
