"use client";

import { useActionState, useEffect, useState } from "react";

import { FormField } from "@garam/design/components/form-field";
import { Refusal } from "@garam/design/components/refusal";
import { Button } from "@garam/design/ui/button";
import { Input } from "@garam/design/ui/input";
import { CONTINUE_PARAM } from "@garam/platform-sdk-ts/return-path";

import type { Locale } from "@/lib/locale";
import { navigate } from "@/lib/navigate";

import { AGE_CONFIRMED } from "../age-confirmed";
import { AUTH_WORDS } from "../words";
import { PasswordInput } from "./password-input";
import {
  registerWithPassword,
  type RegisterField,
  type RegisterWithPasswordState,
} from "../actions";

const initialState: RegisterWithPasswordState = { status: "idle" };

/**
 * Registers a password account (ADR-0353).
 *
 * Opened from an invitation link, the page already holds the token and
 * hands it in as `invitationToken`: it travels as a hidden field, and
 * the account joins the invitation's organization. Opened without one,
 * the account joins nothing, and the form asks for no token.
 *
 * The hints state the bounds the action holds, so a person meets them
 * before submitting rather than after. A refusal is shown under the
 * field it is about, in place of that field's hint, which it would
 * otherwise repeat; one about a token the form holds hidden, or about
 * no field, is shown above the button.
 *
 * `continueTo` is the issuer's authorization request the visitor was
 * sent to sign in for (garam ADR-0340), which the action lands on where
 * it is another app's than the console's. `ageConfirmed` is what the
 * person said of their age, above the form (`RegisterOptions`).
 */
export function PasswordRegisterForm({
  invitationToken: invited = null,
  continueTo = null,
  ageConfirmed,
  locale,
}: {
  invitationToken?: string | null;
  continueTo?: string | null;
  ageConfirmed: boolean;
  locale: Locale;
}) {
  const words = AUTH_WORDS[locale];
  const [state, formAction, pending] = useActionState(
    registerWithPassword,
    initialState,
  );
  // React resets a form once its action has run, so the username is
  // held here: a refusal that cleared it would cost a person what they
  // typed. The password is not held — the reset leaves the field empty
  // for the next attempt.
  const [username, setUsername] = useState("");
  const redirecting = state.status === "redirect";
  useEffect(() => {
    if (state.status === "redirect") navigate(state.to);
  }, [state]);
  const error = state.status === "error" ? state : null;
  const shown: readonly RegisterField[] = ["username", "password"];
  const errorFor = (field: RegisterField) =>
    error?.field === field ? error.message : undefined;

  return (
    <form action={formAction} className="flex w-full flex-col gap-4">
      {continueTo !== null && (
        <input type="hidden" name={CONTINUE_PARAM} value={continueTo} />
      )}
      {invited !== null && (
        <input type="hidden" name="invitationToken" value={invited} />
      )}
      {ageConfirmed && (
        <input type="hidden" name={AGE_CONFIRMED} value="true" />
      )}
      <FormField
        label={words.username}
        hint={errorFor("username") ? undefined : words.usernameHint}
        error={errorFor("username")}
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
      <FormField
        label={words.password}
        hint={errorFor("password") ? undefined : words.passwordHint}
        error={errorFor("password")}
      >
        {(control) => (
          <PasswordInput
            control={control}
            autoComplete="new-password"
            words={words}
          />
        )}
      </FormField>
      {error !== null &&
        (error.field === undefined || !shown.includes(error.field)) && (
          <Refusal>{error.message}</Refusal>
        )}
      <Button
        type="submit"
        disabled={pending || redirecting}
        className="mt-1 h-10 w-full pointer-coarse:h-11"
      >
        {pending || redirecting ? words.creating : words.createAccount}
      </Button>
    </form>
  );
}
