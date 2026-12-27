"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { type SubmitEvent, useRef, useState, useTransition } from "react";

import { Refusal } from "@garam/design/components/refusal";
import { Button } from "@garam/design/ui/button";
import {
  SIGN_IN_METHODS_PATH,
  withReturnPath,
} from "@garam/platform-sdk-ts/return-path";

import { useHydrated } from "@/hooks/use-hydrated";
import type { Locale } from "@/lib/locale";
import { navigate } from "@/lib/navigate";

import { makeHeldAccount } from "../actions";
import { AGE_CONFIRMED } from "../age-confirmed";
import { nameOf, withAny, type ProviderKind, type SignInKind } from "../kinds";
import { AUTH_WORDS } from "../words";
import { AuthTitle } from "./auth-card";
import { ConsentBox } from "./consent-boxes";
import { ACTION, focusField, OUTLINE_ACTION } from "./fields";
import { LAPSED } from "./provider-outcome";

/**
 * What somebody decides whose sign-in at a provider has no account (garam
 * ADR-0462 decisions 10 and 11): to make one, by saying their age, or,
 * where `accounts` have the same address, to sign in to theirs and add
 * this way first. `signIn` leads to signing in to where they were going.
 */
export function HeldSignInCard({
  kind,
  nickname,
  accounts,
  signIn,
  locale,
}: {
  kind: ProviderKind;
  nickname?: string;
  accounts: SignInKind[];
  signIn: string;
  locale: Locale;
}) {
  const words = AUTH_WORDS[locale];
  const router = useRouter();
  const form = useRef<HTMLFormElement>(null);
  const [age, setAge] = useState(false);
  const [asked, setAsked] = useState(false);
  const [refusal, setRefusal] = useState<string | null>(null);
  const [leaving, setLeaving] = useState(false);
  const [pending, startTransition] = useTransition();
  const hydrated = useHydrated();
  const busy = pending || leaving;
  const known = accounts.length > 0;

  function submit(event: SubmitEvent<HTMLFormElement>) {
    event.preventDefault();
    if (busy) return;
    if (!age) {
      setAsked(true);
      focusField(form.current, AGE_CONFIRMED);
      return;
    }
    setRefusal(null);
    startTransition(async () => {
      const answer = await makeHeldAccount({
        ageConfirmed: age,
        separate: known,
      });
      switch (answer.status) {
        case "redirect":
          setLeaving(true);
          navigate(answer.to);
          return;
        case "lapsed":
          setLeaving(true);
          navigate(`/login?error=${LAPSED}`);
          return;
        case "account_elsewhere":
          // Read again, the page says so and asks.
          router.refresh();
          return;
        case "error":
          setRefusal(answer.message);
      }
    });
  }

  return (
    <>
      <AuthTitle>{known ? words.knownTitle : words.createAccount}</AuthTitle>
      {known ? (
        <>
          <p className="mt-2 text-muted-foreground break-keep">
            {words.knownBody({
              name: nameOf(kind, locale),
              by: withAny(accounts, locale),
            })}
          </p>
          <Button asChild className={`mt-5 ${ACTION}`}>
            {/* Signing in goes by its own page load, as every way in. */}
            <a href={connecting(kind)}>{words.connect}</a>
          </Button>
          <p className="mt-4.5 flex items-center gap-3.5 text-muted-foreground before:h-px before:flex-1 before:bg-border after:h-px after:flex-1 after:bg-border">
            {words.or}
          </p>
        </>
      ) : (
        nickname !== undefined && (
          <p className="mt-2 text-muted-foreground wrap-anywhere">
            {words.account(nickname)}
          </p>
        )
      )}
      <form
        ref={form}
        method="post"
        noValidate
        onSubmit={submit}
        className={`mt-5 flex flex-col ${known ? "gap-3" : "gap-5"}`}
      >
        <ConsentBox
          name={AGE_CONFIRMED}
          checked={age}
          onChange={setAge}
          refusal={asked && !age ? words.ageUnconfirmed : undefined}
        >
          {words.ageConfirmed}
        </ConsentBox>
        {refusal !== null && <Refusal>{refusal}</Refusal>}
        <Button
          type="submit"
          variant={known ? "outline" : "default"}
          disabled={busy || !hydrated}
          className={known ? OUTLINE_ACTION : ACTION}
        >
          {busy
            ? words.creating
            : known
              ? words.newAccount
              : words.createAccount}
        </Button>
      </form>
      <TermsNote another={known} locale={locale} />
      {!known && (
        <p className="mt-4 text-center text-muted-foreground">
          {words.haveAccount}{" "}
          <Link
            href={signIn}
            // The way there can hold an invitation token: a prefetch
            // would send it in a request nobody asked for.
            prefetch={false}
            className="text-foreground underline underline-offset-4"
          >
            {words.signIn}
          </Link>
        </p>
      )}
    </>
  );
}

/** Signing in, and back to the question whether to add the held `kind`. */
function connecting(kind: ProviderKind): string {
  const question = `${SIGN_IN_METHODS_PATH}?add=${kind}`;
  return `${withReturnPath("/login", question)}&again=1`;
}

/** What making the account agrees to, and what there is to read. */
function TermsNote({ another, locale }: { another: boolean; locale: Locale }) {
  const words = AUTH_WORDS[locale];
  const links = {
    terms: { href: words.termsHref, label: words.terms },
    privacy: { href: words.privacyHref, label: words.privacy },
  };
  const note = another ? words.termsNoteAnother : words.termsNote;
  return (
    <p className="mt-5 text-center text-muted-foreground break-keep text-pretty">
      {note.split(/\{(terms|privacy)\}/u).map((part, i) => {
        // Every other part is a link's name.
        if (i % 2 === 0) return part;
        const { href, label } = links[part as keyof typeof links];
        return (
          <Link
            key={part}
            href={href}
            // The page stays while they are read.
            target="_blank"
            className="whitespace-nowrap text-foreground underline underline-offset-4"
          >
            {label}
          </Link>
        );
      })}
    </p>
  );
}
