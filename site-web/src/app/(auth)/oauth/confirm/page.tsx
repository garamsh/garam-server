import type { Metadata } from "next";
import Link from "next/link";
import { notFound, redirect } from "next/navigation";

import {
  Card,
  CardContent,
  CardFooter,
  CardHeader,
} from "@garam/design/ui/card";
import { Button } from "@garam/design/ui/button";

import { getSession } from "@/features/auth";
import type { Locale } from "@/lib/locale";
import { readLocale } from "@/lib/locale-server";

import { ApiUnreachableCard } from "../../_components/api-unreachable-card";

/**
 * What the page says, in the language it is served in (ADR-0361).
 */
const WORDS = {
  en: {
    tab: "Sign in to the phone app — garam",
    title: "Sign in to the phone app?",
    warning:
      "If you did not start this sign-in on your phone yourself, cancel.",
    approve: "Sign in",
    cancel: "Cancel",
    another: "Sign in with another account",
    unreachable: { en: "this sign-in", ko: "로그인 화면" },
  },
  ko: {
    tab: "휴대폰 앱 로그인 — garam",
    title: "휴대폰 앱에 로그인할까요?",
    warning: "휴대폰에서 직접 로그인을 시작하지 않았다면 취소해 주세요.",
    approve: "로그인",
    cancel: "취소",
    another: "다른 계정으로 로그인",
    unreachable: { en: "this sign-in", ko: "로그인 화면" },
  },
} satisfies Record<Locale, unknown>;

/**
 * Head metadata for the route; Next.js reads it by name. The address
 * holds the confirmation, so no link followed from here sends it on as
 * a referrer, and no search engine lists it.
 */
export async function generateMetadata(): Promise<Metadata> {
  const locale = await readLocale();
  return {
    title: WORDS[locale].tab,
    referrer: "no-referrer",
    robots: { index: false, follow: false },
  };
}

type Props = {
  searchParams: Promise<Record<string, string | string[] | undefined>>;
};

/**
 * Asks the person whether to sign in to an app whose address another
 * app on the device could claim (ADR-0451). The issuer sends the
 * browser here with `request`, the authorization request's query, and
 * `confirmation`; both go back to it with the button pressed, and it
 * checks them again. Neither button takes the focus, so a key pressed
 * as the page opens signs nobody in.
 */
export default async function ConfirmSignInPage({ searchParams }: Props) {
  const { request, confirmation } = await searchParams;
  if (typeof request !== "string" || typeof confirmation !== "string") {
    notFound();
  }
  const [session, locale] = await Promise.all([getSession(), readLocale()]);
  const words = WORDS[locale];
  if (session.status === "unreachable") {
    return <ApiUnreachableCard subject={words.unreachable} locale={locale} />;
  }
  // The issuer decides what a browser with no live sign-in is shown.
  const authorize = `/api/oauth/authorize?${request}`;
  if (session.status !== "signed-in") redirect(authorize);
  const another = new URLSearchParams({ again: "1", continue: authorize });
  return (
    <Card className="w-full max-w-sm [--card-spacing:--spacing(6)]">
      <CardHeader>
        <h1 className="text-2xl font-semibold tracking-tight text-balance break-keep">
          {words.title}
        </h1>
      </CardHeader>
      <CardContent className="flex flex-col gap-5">
        <div className="flex flex-col gap-2">
          <p className="font-semibold break-words">{session.user.nickname}</p>
          <p className="text-muted-foreground break-keep">{words.warning}</p>
        </div>
        {/* A form posted straight to the issuer: it answers with a
            redirect to the app. */}
        <form
          method="post"
          action="/api/oauth/authorize"
          className="flex flex-col gap-3"
        >
          <input type="hidden" name="request" value={request} />
          <input type="hidden" name="confirmation" value={confirmation} />
          <input type="hidden" name="account" value={session.user.grn} />
          <Button type="submit" name="decision" value="approve">
            {words.approve}
          </Button>
          <Button
            type="submit"
            name="decision"
            value="cancel"
            variant="outline"
          >
            {words.cancel}
          </Button>
        </form>
      </CardContent>
      <CardFooter className="justify-center">
        <Link
          href={`/login?${another}`}
          prefetch={false}
          className="text-foreground underline underline-offset-4"
        >
          {words.another}
        </Link>
      </CardFooter>
    </Card>
  );
}
