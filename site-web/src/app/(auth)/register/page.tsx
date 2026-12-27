import type { Metadata } from "next";
import Link from "next/link";
import { redirect } from "next/navigation";

import {
  Card,
  CardContent,
  CardFooter,
  CardHeader,
} from "@garam/design/ui/card";
import { RegisterOptions, getSession, listProviders } from "@/features/auth";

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

/** What the page says, in the language it is served in (ADR-0361). */
const WORDS = {
  en: {
    tab: "Create an account — garam",
    title: "Create your garam account",
    join: (org: string) => `Create an account to join ${org}`,
    byInvitation: "Joining an organization takes an invitation from it.",
    registered: "Already registered?",
    signIn: "Sign in",
    ageRequired:
      "New here? Confirm you are 14 or older, then choose the button again.",
    unreachable: { en: "the registration form", ko: "가입 양식" },
  },
  ko: {
    tab: "계정 만들기 — garam",
    title: "garam 계정 만들기",
    join: (org: string) => `계정을 만들고 ${org}에 참여하기`,
    byInvitation: "조직에는 그 조직의 초대로만 참여합니다.",
    registered: "이미 계정이 있나요?",
    signIn: "로그인",
    ageRequired: "처음이시면 만 14세 이상인지 확인한 뒤 다시 눌러 주세요.",
    unreachable: { en: "the registration form", ko: "가입 양식" },
  },
} satisfies Record<Locale, unknown>;

/**
 * Head metadata for the register route; Next.js reads it by name. The
 * return path can hold an invitation token, so no link followed from
 * here sends it on as a referrer.
 */
export async function generateMetadata(): Promise<Metadata> {
  const locale = await readLocale();
  return {
    ...pageMetadata({
      path: "/register",
      locale,
      title: WORDS[locale].tab,
      description: PITCH[locale],
    }),
    referrer: "no-referrer",
  };
}

type Props = {
  searchParams: Promise<Record<string, string | string[] | undefined>>;
};

/**
 * Where anyone creates an account (ADR-0353, garam ADR-0421). Reached from an
 * invitation link, the return path carries its token, so the page
 * names the organization and role and the account joins it; reached
 * without one, the account joins nothing yet. An invitation that can
 * no longer be used is said instead of a form that would be refused. A visitor already holding a session
 * is sent on: registering again would mint a second account and sign
 * this browser into it, and lands where a sign-in would.
 *
 * Sent here from `/login` carrying the issuer's authorization request
 * (garam ADR-0340), the page reads the invitation from the console path
 * that request carries, and the form carries the request on.
 *
 * A provider's first sign-in that confirmed no age makes no account and
 * comes back here as `age=required`, which the page says. Every way to
 * make one is here with the box that confirms it (`RegisterOptions`).
 */
export default async function RegisterPage({ searchParams }: Props) {
  const params = await searchParams;
  const target = signInTargetOf(params);
  const [session, locale] = await Promise.all([getSession(), readLocale()]);
  const words = WORDS[locale];
  if (session.status === "signed-in") redirect(landingOf(target));
  if (session.status === "closing") {
    redirect(withSignInTarget("/login", target));
  }
  if (session.status === "unreachable") {
    return <ApiUnreachableCard subject={words.unreachable} locale={locale} />;
  }
  const [providers, invitation] = await Promise.all([
    listProviders(),
    readInvitationContext(target.returnPath, locale),
  ]);

  return (
    <Card className="w-full max-w-sm [--card-spacing:--spacing(6)]">
      <CardHeader className="gap-2">
        <h1 className="text-2xl font-semibold tracking-tight text-balance break-keep">
          {invitation?.usable ? words.join(invitation.orgName) : words.title}
        </h1>
        {invitation === null && (
          <p className="text-pretty text-muted-foreground break-keep">
            {words.byInvitation}
          </p>
        )}
      </CardHeader>
      <CardContent className="flex flex-col gap-5">
        {params.age === "required" && (
          <p role="status" className="text-pretty break-keep">
            {words.ageRequired}
          </p>
        )}
        {invitation !== null && (
          <InvitationContext context={invitation} locale={locale} />
        )}
        {invitation?.usable === false ? null : (
          <RegisterOptions
            providers={providers}
            next={landingOf(target)}
            invitationToken={invitation?.usable ? invitation.token : null}
            continueTo={target.continueTo}
            locale={locale}
          />
        )}
      </CardContent>
      <CardFooter className="justify-center text-muted-foreground">
        <p>
          {words.registered}{" "}
          <Link
            href={withSignInTarget("/login", target)}
            // The return path can hold an invitation token: a prefetch
            // would send it in a request nobody asked for.
            prefetch={false}
            className="text-foreground underline underline-offset-4"
          >
            {words.signIn}
          </Link>
        </p>
      </CardFooter>
    </Card>
  );
}
