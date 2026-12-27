import { getSession } from "@/features/auth";
import { photoAddress } from "@/lib/photo-address";
import { redirectToSignIn } from "@/lib/sign-in-redirect";

import { chooseOrg } from "./chosen-org";
import { listConsoleOrgs } from "./console-orgs";
import { CoworkKeeper } from "./cowork/ports";
import { HeldAccount } from "./held-account";
import { SignOutAsking } from "./sign-out-asking";
import { TermsLine } from "./terms-line";
import { ShellSidebar, ShellTopBar } from "./shell-sidebar";
import { settle } from "./read-chats";
import { RefreshBehind } from "./refresh-behind";
import { TimeZoneSync } from "./time-zone-sync";

/**
 * The sidebar, or below 768 pixels the bar that opens it, and
 * everything they need a request for. The session check stays load-bearing here: `proxy.ts` only
 * checks that a cookie exists, so an expired or revoked session lands
 * on the login page rather than on an empty console.
 *
 * A read the API failed or never answered degrades the control it fed rather
 * than dropping it, so the account menu stays reachable through an
 * outage. The layout mounts this behind a `<Suspense>` with no
 * boundary, so throwing here takes the whole shell down, and a shell
 * that renders is what leaves the page free to report the outage.
 */
export async function ConsoleShell() {
  const [orgs, session] = await Promise.all([
    settle(listConsoleOrgs()),
    settle(getSession()),
  ]);
  if (session?.status === "signed-out") {
    await redirectToSignIn();
  }
  const list = orgs?.status === "ok" ? orgs.orgs : null;
  const nickname =
    session?.status === "signed-in" ? session.user.nickname : null;
  const photo =
    session?.status === "signed-in"
      ? (photoAddress(session.user.photo) ?? "")
      : null;
  const chosen = list && (await chooseOrg(list));
  return (
    <>
      <ShellTopBar
        orgs={list}
        nickname={nickname}
        photo={photo}
        chosen={chosen}
      />
      <ShellSidebar
        orgs={list}
        nickname={nickname}
        photo={photo}
        chosen={chosen}
        notice={<TermsLine place="menu" />}
      />
      <TimeZoneSync />
      <RefreshBehind />
      <CoworkKeeper
        user={session?.status === "signed-in" ? session.user.grn : null}
      />
      <HeldAccount
        user={session?.status === "signed-in" ? session.user.grn : null}
      />
      <SignOutAsking />
    </>
  );
}
