import type { Metadata } from "next";
import Link from "next/link";
import { notFound, redirect } from "next/navigation";

import {
  Card,
  CardContent,
  CardFooter,
  CardHeader,
} from "@garam/design/ui/card";
import {
  AppleSignInButton,
  GoogleSignInButton,
  PasswordSignInForm,
  getSession,
  listProviders,
} from "@/features/auth";
import { APP_PARAM, handoffAppOf } from "@garam/platform-sdk-ts/handoff";
import {
  DEFAULT_RETURN_PATH,
  RETURN_PARAM,
  safeReturnPath,
  withReturnPath,
} from "@garam/platform-sdk-ts/return-path";

import { ApiUnreachableCard } from "../_components/api-unreachable-card";
import {
  InvitationContext,
  readInvitationContext,
} from "../_components/invitation-context";
import { appUrl } from "@/lib/app-url";

/**
 * Head metadata for the sign-in route; Next.js reads it by name. The
 * return path can hold an invitation token, so no link followed from
 * here sends it on as a referrer.
 */
export const metadata: Metadata = {
  title: "Sign in — garam",
  referrer: "no-referrer",
};

type Props = {
  searchParams: Promise<Record<string, string | string[] | undefined>>;
};

/**
 * The way in. A visitor who already holds a valid session is sent on
 * to the app they came for instead of being offered the form again:
 * the console, unless the address names another (ADR-0135). One off the
 * list has no page here, rather than signing in to another app. An API
 * that did not answer is said out loud: every way in from here runs
 * through it, so offering the buttons would be offering a door that is
 * shut.
 *
 * Which provider buttons appear is the backend's answer rather than
 * this build's assumption (ADR-0010): a provider it has not registered
 * has no login route, so a button for one would lead to a 404.
 *
 * A visitor the proxy sent here carries where they were going as the
 * return path, and signing in lands there. Where that is an invitation,
 * the page names the organization and role it admits to, and the way to
 * register carries the invitation along. Invitations and registering
 * are the console's alone, so a path of another app's reads no
 * invitation and that link does not carry it.
 */
export default async function LoginPage({ searchParams }: Props) {
  const params = await searchParams;
  const app = handoffAppOf(params[APP_PARAM]);
  if (app === null) notFound();
  const returnPath = safeReturnPath(params[RETURN_PARAM], app);
  const session = await getSession();
  if (session.status === "signed-in") {
    redirect(appUrl(app, returnPath ?? DEFAULT_RETURN_PATH[app]));
  }
  if (session.status === "unreachable") {
    return <ApiUnreachableCard subject="the way in" />;
  }
  const [providers, invitation] = await Promise.all([
    listProviders(),
    readInvitationContext(app === "console" ? returnPath : null),
  ]);
  const offersApple = providers.includes("apple");
  const offersGoogle = providers.includes("google");
  // Apple's first, as discussion 9 decided; a name for each the backend
  // registered, so the copy names no provider it does not offer.
  const providerNames = [
    ...(offersApple ? ["Apple"] : []),
    ...(offersGoogle ? ["Google"] : []),
  ].join(" or ");
  return (
    <Card className="w-full max-w-sm [--card-spacing:--spacing(6)]">
      <CardHeader className="gap-2">
        <h1 className="text-2xl tracking-tight">
          {invitation?.usable
            ? `Sign in to join ${invitation.orgName}`
            : "Sign in to garam"}
        </h1>
        <p className="text-pretty text-muted-foreground">
          {/* Only where the backend registered a provider can a
              sign-in create an account, and a failed read is not
              told apart from none. The membership sentence below
              holds in every configuration. */}
          {invitation?.usable
            ? "Sign in to accept the invitation, or create an account if you don't have one yet."
            : `${
                providerNames !== ""
                  ? `Use the account you registered, or the ${providerNames} account your organization invited. Signing in with ${providerNames} creates an account the first time.`
                  : "Use the account you registered."
              } Membership in an organization is by invitation, not by signup.`}
        </p>
      </CardHeader>
      <CardContent className="flex flex-col gap-6">
        {invitation !== null && <InvitationContext context={invitation} />}
        <PasswordSignInForm app={app} returnPath={returnPath} />
        {providerNames !== "" && (
          <>
            <div className="flex items-center gap-3">
              <span aria-hidden className="h-px flex-1 bg-border" />
              <span className="text-muted-foreground">or</span>
              <span aria-hidden className="h-px flex-1 bg-border" />
            </div>
            <div className="flex flex-col items-center gap-3">
              {offersApple && (
                <AppleSignInButton app={app} returnPath={returnPath} />
              )}
              {offersGoogle && (
                <GoogleSignInButton app={app} returnPath={returnPath} />
              )}
            </div>
          </>
        )}
      </CardContent>
      <CardFooter className="flex-col gap-2 text-muted-foreground">
        <p>
          {invitation?.usable
            ? "No garam account yet?"
            : "Holding an invitation and no account yet?"}{" "}
          <Link
            href={withReturnPath(
              "/register",
              app === "console" ? returnPath : null,
            )}
            // The return path can hold an invitation token: a prefetch
            // would send it in a request nobody asked for.
            prefetch={false}
            className="text-foreground underline underline-offset-4"
          >
            Create one
          </Link>
        </p>
        <Link href="/" className="transition-colors hover:text-foreground">
          Back to the home page
        </Link>
      </CardFooter>
    </Card>
  );
}
