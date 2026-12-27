"use client";

import { CheckIcon } from "lucide-react";
import Link from "next/link";
import { useId, useState } from "react";

import type { Locale } from "@/lib/locale";

import { AGE_CONFIRMED } from "../age-confirmed";
import { AUTH_WORDS } from "../words";

/** The terms box's name. It is asked for here and sent nowhere else. */
export const TERMS_AGREED = "termsAgreed";

/**
 * What a person says before an account is made: that they are of the age
 * one takes, and that they agree to the terms. `asked` says that somebody
 * tried to make one, which is when an unchecked box says why.
 */
export function useConsent() {
  const [age, setAge] = useState(false);
  const [terms, setTerms] = useState(false);
  const [asked, setAsked] = useState(false);
  return { age, terms, asked, setAge, setTerms, setAsked };
}

export type Consent = ReturnType<typeof useConsent>;

/** The names of the boxes still to check, in the order they are drawn. */
export function uncheckedBoxes({ age, terms }: Consent): string[] {
  return [age ? null : AGE_CONFIRMED, terms ? null : TERMS_AGREED].filter(
    (name) => name !== null,
  );
}

/**
 * The two boxes. The privacy policy is something to read and is never
 * agreed to, so it is no part of them.
 */
export function ConsentBoxes({
  consent,
  locale,
}: {
  consent: Consent;
  locale: Locale;
}) {
  const words = AUTH_WORDS[locale];
  return (
    <div className="flex flex-col gap-2.5 pt-1 pointer-coarse:gap-0">
      <ConsentBox
        name={AGE_CONFIRMED}
        checked={consent.age}
        onChange={consent.setAge}
        refusal={
          consent.asked && !consent.age ? words.ageUnconfirmed : undefined
        }
      >
        {words.ageConfirmed}
      </ConsentBox>
      <ConsentBox
        name={TERMS_AGREED}
        checked={consent.terms}
        onChange={consent.setTerms}
        refusal={
          consent.asked && !consent.terms ? words.termsUnconfirmed : undefined
        }
      >
        {words.termsBefore}
        <Link
          href={words.termsHref}
          // What was typed stays on this tab while the terms are read.
          target="_blank"
          className="underline underline-offset-4"
        >
          {words.terms}
        </Link>
        {words.termsAfter}
      </ConsentBox>
    </div>
  );
}

/** One box, and why it has to be checked once somebody left it. */
export function ConsentBox({
  name,
  checked,
  onChange,
  refusal,
  children,
}: {
  name: string;
  checked: boolean;
  onChange: (checked: boolean) => void;
  refusal?: string;
  children: React.ReactNode;
}) {
  const errorId = useId();
  return (
    <div className="flex flex-col gap-1.5">
      <label className="flex items-center gap-2.5 pointer-coarse:min-h-11">
        <span className="relative flex shrink-0">
          <input
            type="checkbox"
            name={name}
            value="true"
            checked={checked}
            onChange={(event) => onChange(event.target.checked)}
            aria-invalid={refusal !== undefined || undefined}
            aria-describedby={refusal !== undefined ? errorId : undefined}
            className="peer size-4 appearance-none rounded-[3px] border border-input checked:border-primary checked:bg-primary focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring aria-invalid:border-destructive"
          />
          <CheckIcon
            aria-hidden="true"
            className="pointer-events-none absolute inset-0.5 hidden size-3 text-primary-foreground peer-checked:block"
          />
        </span>
        <span>{children}</span>
      </label>
      {refusal !== undefined && (
        <p
          id={errorId}
          role="alert"
          className="text-xs leading-[18px] text-destructive"
        >
          {refusal}
        </p>
      )}
    </div>
  );
}
