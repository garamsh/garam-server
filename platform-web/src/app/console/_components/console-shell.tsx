import { getSession } from "@/features/auth";
import { redirectToSignIn } from "@/lib/sign-in-redirect";

import { listConsoleOrgs } from "./console-orgs";
import { ShellList } from "./shell-list";
import { ShellRail } from "./shell-rail";

/**
 * The rail and the list column, and everything they need a request
 * for. The session check stays load-bearing here: `proxy.ts` only
 * checks that a cookie exists, so an expired or revoked session lands
 * on the login page rather than on an empty console.
 *
 * A read the API never answered degrades the control it fed rather
 * than dropping it, so the account menu stays reachable through an
 * outage. The layout mounts this behind a `<Suspense>` with no
 * boundary, so throwing here takes the whole shell down, and a shell
 * that renders is what leaves the page free to report the outage.
 */
export async function ConsoleShell() {
  const [orgs, session] = await Promise.all([listConsoleOrgs(), getSession()]);
  if (session.status === "signed-out") {
    await redirectToSignIn();
  }
  const list = orgs.status === "ok" ? orgs.orgs : null;
  return (
    <>
      <ShellRail
        orgs={list}
        nickname={session.status === "signed-in" ? session.user.nickname : null}
      />
      <ShellList orgs={list} />
    </>
  );
}
