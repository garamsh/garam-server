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
  PasswordSignInReveal,
  getSession,
  listProviders,
} from "@/features/auth";
import { Refusal } from "@garam/design/components/refusal";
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

/**
 * What the backend's provider callback sends back here when a sign-in
 * did not finish at the provider, as the `error` parameter. Another
 * value says nothing this page knows how to put in words, so it shows
 * nothing.
 */
const PROVIDER_OUTCOMES = {
  oauth_cancelled:
    "Sign-in was cancelled at the provider. Choose a way in to try again.",
  oauth_failed:
    "The provider did not complete the sign-in. Try again, or use another way in.",
} as const;

function providerOutcomeOf(
  value: string | string[] | undefined,
): keyof typeof PROVIDER_OUTCOMES | null {
  return typeof value === "string" && Object.hasOwn(PROVIDER_OUTCOMES, value)
    ? (value as keyof typeof PROVIDER_OUTCOMES)
    : null;
}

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
 * has no login route, so a button for one would lead to a 404. Where it
 * registered one, the buttons come first and the password form is one link
 * below them, for an account that holds only a password; where none,
 * the form and the way to register are shown directly.
 *
 * A visitor the proxy sent here carries where they were going as the
 * return path, and signing in lands there. Where that is an invitation,
 * the page names the organization and role it admits to, and the way to
 * register, where offered, carries the invitation along. Invitations and registering
 * are the console's alone, so a path of another app's reads no
 * invitation and that link does not carry it.
 */
export default async function LoginPage({ searchParams }: Props) {
  const params = await searchParams;
  const app = handoffAppOf(params[APP_PARAM]);
  if (app === null) notFound();
  const returnPath = safeReturnPath(params[RETURN_PARAM], app);
  const providerOutcome = providerOutcomeOf(params.error);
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
  // The page is the provider buttons where the backend registered any
  // (#2460 §9), with the password form behind a link. The form and the
  // way to register are shown directly for a deployment that
  // registered none.
  const offersProvider = offersApple || offersGoogle;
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
              told apart from none. */}
          {offersProvider
            ? invitation?.usable
              ? "Sign in to accept the invitation. Your first sign-in creates your account."
              : "Your first sign-in creates your account."
            : invitation?.usable
              ? "Sign in to accept the invitation, or create an account if you don't have one yet."
              : "Use the account you registered. Membership in an organization is by invitation, not by signup."}
        </p>
      </CardHeader>
      <CardContent className="flex flex-col gap-6">
        {/* A cancel is the person's own choice and reads as a note; a
            provider that did not finish is a refusal. */}
        {providerOutcome === "oauth_cancelled" && (
          <p role="status" className="text-muted-foreground">
            {PROVIDER_OUTCOMES.oauth_cancelled}
          </p>
        )}
        {providerOutcome === "oauth_failed" && (
          <Refusal>{PROVIDER_OUTCOMES.oauth_failed}</Refusal>
        )}
        {invitation !== null && <InvitationContext context={invitation} />}
        {offersProvider ? (
          // Apple's first, as discussion 9 decided.
          <div className="flex flex-col items-center gap-3">
            {offersApple && (
              <AppleSignInButton app={app} returnPath={returnPath} />
            )}
            {offersGoogle && (
              <GoogleSignInButton app={app} returnPath={returnPath} />
            )}
            <PasswordSignInReveal app={app} returnPath={returnPath} />
          </div>
        ) : (
          <PasswordSignInForm app={app} returnPath={returnPath} />
        )}
      </CardContent>
      <CardFooter className="flex-col gap-2 text-muted-foreground">
        {!offersProvider && (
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
        )}
        <Link href="/" className="transition-colors hover:text-foreground">
          Back to the home page
        </Link>
      </CardFooter>
    </Card>
  );
}
