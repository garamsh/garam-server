import type { Metadata } from "next";
import { redirect } from "next/navigation";

import {
  AUTH_WORDS,
  AuthCard,
  AuthTitle,
  LAPSED,
  SignInMethods,
  getSession,
  isKnown,
  isProvider,
  listMySignIns,
  listProviders,
  lookupHeldSignIn,
  type HeldSignIn,
  type MethodsView,
  type SignInKind,
} from "@/features/auth";
import { GaramUnreachableError, isUnauthenticated } from "@/lib/garam";
import type { Locale } from "@/lib/locale";
import { readLocale } from "@/lib/locale-server";
import {
  DEFAULT_RETURN_PATH,
  SIGN_IN_METHODS_PATH,
  safeLandingPath,
  withReturnPath,
} from "@garam/platform-sdk-ts/return-path";

import { ApiUnreachableCard } from "../_components/api-unreachable-card";

const WORDS = {
  en: {
    tab: "Sign-in methods — garam",
    unreachable: { en: "your sign-in methods", ko: "로그인 방법" },
  },
  ko: {
    tab: "로그인 방법 — garam",
    unreachable: { en: "your sign-in methods", ko: "로그인 방법" },
  },
} satisfies Record<Locale, unknown>;

/** Head metadata for the route; Next.js reads it by name. */
export async function generateMetadata(): Promise<Metadata> {
  return {
    title: WORDS[await readLocale()].tab,
    robots: { index: false },
  };
}

type Params = Record<string, string | string[] | undefined>;

/**
 * Where the signed-in person adds a way to sign in and takes one off
 * (garam ADR-0462 decision 5). It is the site's, since a way is proven on
 * the host a person signs in on. `add` and `remove` name the way the page
 * opens on, coming back from a provider or from signing in again, and
 * change nothing. Somebody signed out signs in first and comes back.
 * `shown` names the account the screen that led here was drawn for: where
 * the browser is signed in as another, the page stops at saying so.
 * `account` is the one the app named, to go back to the console with.
 */
export default async function SignInMethodsPage({
  searchParams,
}: {
  searchParams: Promise<Params>;
}) {
  const [params, locale] = await Promise.all([searchParams, readLocale()]);
  const read = await readMethods();
  if (read === "signed-out") redirect(signingIn(params));
  if (read === "unreachable") {
    return (
      <ApiUnreachableCard subject={WORDS[locale].unreachable} locale={locale} />
    );
  }
  const { user, signIns, providers, held } = read;
  const kept = keptOf(params);
  if (kept.shown !== undefined && kept.shown !== user.grn) {
    return (
      <OtherAccount
        nickname={user.nickname}
        app={kept.account}
        locale={locale}
      />
    );
  }
  return (
    <AuthCard>
      <SignInMethods
        // Read again on another account, it starts over.
        key={user.grn}
        account={user}
        hasPassword={user.hasPassword === true}
        {...signIns}
        providers={providers}
        opened={openedOn(
          params,
          signIns.ways.map((way) => way.kind),
          providers,
          held,
        )}
        kept={kept}
        locale={locale}
      />
    </AuthCard>
  );
}

function OtherAccount({
  nickname,
  app,
  locale,
}: {
  nickname: string;
  app?: string;
  locale: Locale;
}) {
  const words = AUTH_WORDS[locale];
  const query =
    app === undefined ? "" : `?${new URLSearchParams({ account: app })}`;
  return (
    <AuthCard>
      <AuthTitle>{words.otherAccount}</AuthTitle>
      <p className="mt-2 text-muted-foreground wrap-anywhere">
        {words.account(nickname)}
      </p>
      <p className="mt-5 text-center">
        {/* The console's own page, which the proxy sends it on to. */}
        <a
          href={`/console/account${query}`}
          className="underline underline-offset-4"
        >
          {words.backToAccount}
        </a>
      </p>
    </AuthCard>
  );
}

/** A user's GRN, as `GET /v1/me` answers it. */
const USER_GRN = /^grn:root\/iam\/user\/[a-z0-9-]{1,64}$/;

/** The accounts the address names; a value that is not one is dropped. */
function keptOf({ shown, account }: Params): {
  shown?: string;
  account?: string;
} {
  const grn = (value: Params[string]) =>
    typeof value === "string" && USER_GRN.test(value) ? value : undefined;
  return {
    ...(grn(shown) !== undefined && { shown: grn(shown) }),
    ...(grn(account) !== undefined && { account: grn(account) }),
  };
}

async function readMethods() {
  const session = await getSession();
  if (session.status === "unreachable") return "unreachable";
  // An account being deleted changes no way: the ways in say so.
  if (session.status !== "signed-in") return "signed-out";
  try {
    const [signIns, providers, held] = await Promise.all([
      listMySignIns(),
      listProviders(),
      lookupHeldSignIn(),
    ]);
    return { user: session.user, signIns, providers, held };
  } catch (error) {
    if (isUnauthenticated(error)) return "signed-out";
    if (error instanceof GaramUnreachableError) return "unreachable";
    throw error;
  }
}

/** Signing in, and back to this page as `params` opened it. */
function signingIn(params: Params): string {
  const { add, remove } = params;
  const query = String(
    new URLSearchParams({
      ...(isKnown(add) ? { add } : isKnown(remove) ? { remove } : {}),
      ...keptOf(params),
    }),
  );
  return withReturnPath(
    "/login",
    query === "" ? SIGN_IN_METHODS_PATH : `${SIGN_IN_METHODS_PATH}?${query}`,
  );
}

/** What the page's address opens it on. */
function openedOn(
  { add, remove, error }: Params,
  ways: SignInKind[],
  providers: string[],
  held: HeldSignIn | null,
): MethodsView {
  if (isKnown(remove) && ways.includes(remove) && ways.length > 1) {
    return { name: "remove", kind: remove };
  }
  if (isKnown(add) && !ways.includes(add)) {
    if (add === "email" && providers.includes(add)) return { name: "email" };
    if (isProvider(add)) {
      if (held?.kind !== add) return { name: "list", outcome: LAPSED };
      const landing = safeLandingPath(held.next) ?? DEFAULT_RETURN_PATH;
      return {
        name: "ask",
        kind: add,
        person: held.nickname,
        expiresAt: held.expiresAt,
        // The login of a first sign-in goes on to where it was going.
        landing: held.add || landing === DEFAULT_RETURN_PATH ? null : landing,
      };
    }
  }
  return { name: "list", outcome: error };
}
