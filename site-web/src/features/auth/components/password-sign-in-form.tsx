"use client";

import { useActionState, useEffect, useState } from "react";

import { FormField } from "@garam/design/components/form-field";
import { Refusal } from "@garam/design/components/refusal";
import { Button } from "@garam/design/ui/button";
import { Input } from "@garam/design/ui/input";
import { RETURN_PARAM } from "@garam/platform-sdk-ts/return-path";

import type { Locale } from "@/lib/locale";
import { navigate } from "@/lib/navigate";

import { AUTH_WORDS } from "../words";
import { PasswordInput } from "./password-input";
import { signInWithPassword, type SignInWithPasswordState } from "../actions";

const initialState: SignInWithPasswordState = { status: "idle" };

/**
 * Signs in with a username and a password (ADR-0041).
 *
 * The fields carry no rule of their own. A wrong password and a
 * username no account holds are one answer, so the form asks nothing
 * about either before sending them and renders the single refusal the
 * action returns above the button, marking neither field as the wrong
 * one (ADR-0041).
 *
 * `next` is where the sign-in lands: the issuer's authorization request
 * it continues to, or a console path; the action lands there once
 * signed in. `onForgot` opens the way to replace a password, and is there
 * where this garam mails codes, whose accounts sign in with an address in
 * the username's field.
 */
export function PasswordSignInForm({
  next = null,
  onForgot,
  locale,
}: {
  next?: string | null;
  onForgot?: () => void;
  locale: Locale;
}) {
  const words = AUTH_WORDS[locale];
  const [state, formAction, pending] = useActionState(
    signInWithPassword,
    initialState,
  );
  // React resets a form once its action has run, so the username is
  // held here: a refusal that cleared it would make a person type it
  // again to read the answer. The password is not held — the reset
  // leaves the field empty for the next attempt.
  const [username, setUsername] = useState("");
  useEffect(() => {
    if (state.status === "redirect") navigate(state.to);
  }, [state]);

  return (
    <form action={formAction} className="flex w-full flex-col gap-4">
      {next !== null && (
        <input type="hidden" name={RETURN_PARAM} value={next} />
      )}
      <FormField
        label={onForgot === undefined ? words.username : words.emailOrUsername}
      >
        {(control) => (
          <Input
            {...control}
            name="username"
            required
            value={username}
            onChange={(event) => setUsername(event.target.value)}
            autoComplete="username"
            autoCapitalize="none"
            spellCheck={false}
            className="h-10 pointer-coarse:h-11"
          />
        )}
      </FormField>
      <FormField label={words.password}>
        {(control) => (
          <PasswordInput
            control={control}
            autoComplete="current-password"
            words={words}
          />
        )}
      </FormField>
      {state.status === "error" && <Refusal>{state.message}</Refusal>}
      <Button
        type="submit"
        disabled={pending || state.status === "redirect"}
        className="mt-1 h-10 w-full pointer-coarse:h-11"
      >
        {pending || state.status === "redirect"
          ? words.signingIn
          : words.signIn}
      </Button>
      {onForgot !== undefined && (
        <Button
          type="button"
          variant="link"
          onClick={onForgot}
          className="self-start px-0 pointer-coarse:h-11"
        >
          {words.forgotPassword}
        </Button>
      )}
    </form>
  );
}
