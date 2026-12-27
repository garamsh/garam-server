import type { Metadata } from "next";
import Link from "next/link";
import { redirect } from "next/navigation";

import {
  Card,
  CardContent,
  CardFooter,
  CardHeader,
} from "@garam/design/ui/card";
import {
  AppleSignInButton,
  ClosingAccount,
  GoogleSignInButton,
  PasswordSignInReveal,
  PasswordWayIn,
  getSession,
  listProviders,
  type AccountDeletion,
} from "@/features/auth";
import { Refusal } from "@garam/design/components/refusal";

import { ApiUnreachableCard } from "../_components/api-unreachable-card";
import {
  InvitationContext,
  readInvitationContext,
} from "../_components/invitation-context";
import {
  landingOf,
  signInTargetOf,
  withSignInTarget,
} from "@/lib/sign-in-target";
import type { Locale } from "@/lib/locale";
import { readLocale } from "@/lib/locale-server";
import { pageMetadata } from "@/lib/page-metadata";
import { PITCH } from "@/lib/pitch";

/**
 * Head metadata for the sign-in route; Next.js reads it by name. The
 * return path can hold an invitation token, so no link followed from
 * here sends it on as a referrer.
 */
export async function generateMetadata(): Promise<Metadata> {
  const locale = await readLocale();
  return {
    ...pageMetadata({
      path: "/login",
      locale,
      title: WORDS[locale].tab,
      description: PITCH[locale],
    }),
    referrer: "no-referrer",
  };
}

/**
 * What the page says, in the language it is served in (ADR-0361).
 * `outcomes` is what the backend's provider callback sends back here
 * when a sign-in did not finish at the provider, as the `error`
 * parameter. Another value says nothing this page knows how to put in
 * words, so it shows nothing.
 */
const WORDS = {
  en: {
    tab: "Sign in — garam",
    title: "Sign in to garam",
    join: (org: string) => `Sign in to join ${org}`,
    noAccount: "No account yet?",
    createAccount: "Create an account",
    unreachable: { en: "the way in", ko: "로그인 화면" },
    outcomes: {
      oauth_cancelled:
        "Sign-in was cancelled at the provider. Choose a way in to try again.",
      oauth_failed:
        "The provider did not complete the sign-in. Try again, or use another way in.",
      account_erasing: "This account is being deleted.",
      too_many_sign_ins:
        "Too many sign-ins were started from your network. Wait a few minutes, then try again.",
    },
  },
  ko: {
    tab: "로그인 — garam",
    title: "garam에 로그인",
    join: (org: string) => `로그인하고 ${org}에 참여하기`,
    noAccount: "계정이 없나요?",
    createAccount: "계정 만들기",
    unreachable: { en: "the way in", ko: "로그인 화면" },
    outcomes: {
      oauth_cancelled: "로그인을 취소했습니다. 다시 하려면 방법을 고르세요.",
      oauth_failed:
        "로그인이 끝나지 않았습니다. 다시 시도하거나 다른 방법을 쓰세요.",
      account_erasing: "이 계정은 삭제되고 있습니다.",
      too_many_sign_ins:
        "이 네트워크에서 로그인을 너무 많이 시작했습니다. 몇 분 뒤에 다시 시도하세요.",
    },
  },
} satisfies Record<Locale, unknown>;

type ProviderOutcome = keyof (typeof WORDS)["en"]["outcomes"];

function providerOutcomeOf(
  value: string | string[] | undefined,
): ProviderOutcome | null {
  return typeof value === "string" && Object.hasOwn(WORDS.en.outcomes, value)
    ? (value as ProviderOutcome)
    : null;
}

/**
 * The organizations that hold a deletion up: those the person must hand
 * over or delete, once its date is past.
 */
function holdingUp({ dueAt, handOver }: AccountDeletion): string[] {
  return dueAt !== undefined && Date.parse(dueAt) < Date.now()
    ? handOver.map((org) => org.name)
    : [];
}

type Props = {
  searchParams: Promise<Record<string, string | string[] | undefined>>;
};

/**
 * The way in. A visitor who already holds a valid session is sent on
 * to where a sign-in would land instead of being offered the form
 * again, unless the issuer asked for a sign-in again (`again=1`), as it
 * does before an account is deleted. One who holds the session of an
 * account being deleted is shown that alone (garam ADR-0420). An API
 * that did not answer is said out loud: every way in from here runs
 * through it, so offering the buttons would be offering a door that is
 * shut.
 *
 * Which provider buttons appear is the backend's answer rather than
 * this build's assumption (ADR-0010): a provider it has not registered
 * has no login route, so a button for one would lead to a 404. Where it
 * registered one, the buttons come first and the password form is one link
 * below them, for an account that holds only a password; where none,
 * the form is shown directly. The way to register is offered either
 * way, since anyone may create a password account (ADR-0353).
 *
 * A visitor the issuer found signed out carries its authorization
 * request as `continue` (garam ADR-0340), and every way in lands there.
 * The console path that request carries, or the one `next` names
 * without it, is read only for an invitation: the page names the
 * organization and role it admits to, and the way to register, where
 * offered, carries the invitation along.
 */
export default async function LoginPage({ searchParams }: Props) {
  const params = await searchParams;
  const target = signInTargetOf(params);
  const landing = landingOf(target);
  const providerOutcome = providerOutcomeOf(params.error);
  const [session, locale] = await Promise.all([getSession(), readLocale()]);
  const words = WORDS[locale];
  if (session.status === "signed-in" && params.again !== "1") {
    redirect(landing);
  }
  if (session.status === "closing") {
    const { dueAt, nickname } = session.deletion;
    // Kept meanwhile, on another device.
    if (dueAt === undefined) redirect(landing);
    return (
      <ClosingAccount
        nickname={nickname}
        dueAt={dueAt}
        heldBy={holdingUp(session.deletion)}
        next={landing}
        locale={locale}
      />
    );
  }
  if (session.status === "unreachable") {
    return <ApiUnreachableCard subject={words.unreachable} locale={locale} />;
  }
  const [providers, invitation] = await Promise.all([
    listProviders(),
    readInvitationContext(target.returnPath, locale),
  ]);
  const offersApple = providers.includes("apple");
  const offersGoogle = providers.includes("google");
  // The page is the provider buttons where the backend registered any
  // (#2460 §9), with the password form behind a link. The form is shown
  // directly for a deployment that registered none.
  const offersProvider = offersApple || offersGoogle;
  return (
    <Card className="w-full max-w-sm [--card-spacing:--spacing(6)]">
      <CardHeader>
        <h1 className="text-2xl font-semibold tracking-tight text-balance break-keep">
          {invitation?.usable ? words.join(invitation.orgName) : words.title}
        </h1>
      </CardHeader>
      <CardContent className="flex flex-col gap-5">
        {/* A cancel is the person's own choice and reads as a note; a
            provider that did not finish is a refusal. */}
        {providerOutcome === "oauth_cancelled" && (
          <p role="status" className="text-muted-foreground">
            {words.outcomes.oauth_cancelled}
          </p>
        )}
        {providerOutcome !== null && providerOutcome !== "oauth_cancelled" && (
          <Refusal>{words.outcomes[providerOutcome]}</Refusal>
        )}
        {invitation !== null && (
          <InvitationContext context={invitation} locale={locale} />
        )}
        {offersProvider ? (
          // Apple's first, as discussion 9 decided. Every way in is one
          // button of the form's width, 12px apart.
          <div className="flex flex-col gap-3">
            {offersApple && (
              <AppleSignInButton next={landing} locale={locale} />
            )}
            {offersGoogle && (
              <GoogleSignInButton next={landing} locale={locale} />
            )}
            <PasswordSignInReveal
              next={landing}
              providers={providers}
              locale={locale}
            />
          </div>
        ) : (
          <PasswordWayIn next={landing} providers={providers} locale={locale} />
        )}
      </CardContent>
      <CardFooter className="justify-center text-muted-foreground">
        {/* Anyone may create a password account (ADR-0353), so the
            way to one is offered beside every way in. The brand above
            the card is the way home. */}
        <p>
          {words.noAccount}{" "}
          <Link
            href={withSignInTarget("/register", target)}
            // The return path can hold an invitation token: a prefetch
            // would send it in a request nobody asked for.
            prefetch={false}
            className="text-foreground underline underline-offset-4"
          >
            {words.createAccount}
          </Link>
        </p>
      </CardFooter>
    </Card>
  );
}
