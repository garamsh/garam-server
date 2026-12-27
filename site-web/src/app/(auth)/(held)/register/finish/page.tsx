import type { Metadata } from "next";
import { redirect } from "next/navigation";

import {
  AuthCard,
  HeldSignInCard,
  LAPSED,
  lookupHeldSignIn,
} from "@/features/auth";
import { GaramUnreachableError } from "@/lib/garam";
import type { Locale } from "@/lib/locale";
import { readLocale } from "@/lib/locale-server";
import { targetOfLanding, withSignInTarget } from "@/lib/sign-in-target";
import {
  DEFAULT_RETURN_PATH,
  safeLandingPath,
} from "@garam/platform-sdk-ts/return-path";

import { ApiUnreachableCard } from "../../../_components/api-unreachable-card";

const WORDS = {
  en: {
    tab: "Create an account — garam",
    unreachable: { en: "the registration form", ko: "가입 양식" },
  },
  ko: {
    tab: "계정 만들기 — garam",
    unreachable: { en: "the registration form", ko: "가입 양식" },
  },
} satisfies Record<Locale, unknown>;

/** Head metadata for the route; Next.js reads it by name. */
export async function generateMetadata(): Promise<Metadata> {
  return {
    title: WORDS[await readLocale()].tab,
    referrer: "no-referrer",
    robots: { index: false },
  };
}

/**
 * Where a first sign-in at a provider lands before an account is made
 * (garam ADR-0462 decisions 9 to 11). It is outside the register route's
 * layout, since the card names the privacy policy itself. With nothing
 * held, or no longer, the page has nothing to ask and says at the ways in
 * that the sign-in did not finish.
 */
export default async function FinishPage() {
  const locale = await readLocale();
  const held = await readHeld();
  if (held === "unreachable") {
    return (
      <ApiUnreachableCard subject={WORDS[locale].unreachable} locale={locale} />
    );
  }
  if (held === null) redirect(`/login?error=${LAPSED}`);
  const landing = safeLandingPath(held.next) ?? DEFAULT_RETURN_PATH;
  // One proven for an account there is makes none.
  if (held.add) redirect(landing);
  return (
    <AuthCard>
      <HeldSignInCard
        kind={held.kind}
        nickname={held.nickname}
        accounts={held.accounts}
        signIn={withSignInTarget("/login", targetOfLanding(landing))}
        locale={locale}
      />
    </AuthCard>
  );
}

async function readHeld() {
  try {
    return await lookupHeldSignIn();
  } catch (error) {
    if (error instanceof GaramUnreachableError) return "unreachable";
    throw error;
  }
}
