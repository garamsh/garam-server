"use client";

import {
  type SubmitEvent,
  useActionState,
  useEffect,
  useRef,
  useState,
} from "react";

import { FormField } from "@garam/design/components/form-field";
import { Refusal } from "@garam/design/components/refusal";
import { Button } from "@garam/design/ui/button";
import { Input } from "@garam/design/ui/input";
import {
  parsePassword,
  parseUsername,
} from "@garam/platform-sdk-ts/password-credentials";
import { CONTINUE_PARAM } from "@garam/platform-sdk-ts/return-path";

import type { Locale } from "@/lib/locale";
import { navigate } from "@/lib/navigate";

import {
  registerWithPassword,
  type RegisterField,
  type RegisterWithPasswordState,
} from "../actions";
import { refusalIn } from "../refusal-words";
import { AUTH_WORDS } from "../words";
import { ConsentBoxes, uncheckedBoxes, type Consent } from "./consent-boxes";
import { ACTION, CONTROL, FIELD, focusField } from "./fields";
import { PasswordInput } from "./password-input";

const initialState: RegisterWithPasswordState = { status: "idle" };

type Errors = Partial<Record<RegisterField, string>>;

/**
 * Registers a password account (ADR-0353).
 *
 * Opened from an invitation link, the page already holds the token and
 * hands it in as `invitationToken`: it travels as a hidden field, and
 * the account joins the invitation's organization. Opened without one,
 * the account joins nothing, and the form asks for no token.
 *
 * A field's rule is said from the field's first press until it is met, and
 * a refusal in its place. The script refuses what it can tell by itself, all of it at once;
 * without it the action holds the same rules. A refusal about a token the
 * form holds hidden, or about no field, is shown above the button.
 *
 * `continueTo` is the issuer's authorization request the visitor was
 * sent to sign in for (garam ADR-0340), which the action lands on where
 * it is another app's than the console's.
 */
export function PasswordRegisterForm({
  consent,
  invitationToken: invited = null,
  continueTo = null,
  locale,
}: {
  consent: Consent;
  invitationToken?: string | null;
  continueTo?: string | null;
  locale: Locale;
}) {
  const words = AUTH_WORDS[locale];
  const [state, formAction, pending] = useActionState(
    registerWithPassword,
    initialState,
  );
  const form = useRef<HTMLFormElement>(null);
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [touched, setTouched] = useState({ username: false, password: false });
  /** What the form refused by itself, in place of the action's answer. */
  const [found, setFound] = useState<Errors | null>(null);
  const [answered, setAnswered] = useState(state);
  if (answered !== state) {
    setAnswered(state);
    // A refusal keeps everything typed but the password.
    if (state.status === "error") setPassword("");
  }
  const redirecting = state.status === "redirect";
  useEffect(() => {
    if (state.status === "redirect") navigate(state.to);
    else if (state.status === "error" && state.field !== undefined) {
      focusField(form.current, state.field);
    }
  }, [state]);

  const error = state.status === "error" && found === null ? state : null;
  const shown: readonly RegisterField[] = ["username", "password"];
  const errorFor = (field: RegisterField) =>
    found?.[field] ?? (error?.field === field ? error.message : undefined);

  function check(event: SubmitEvent<HTMLFormElement>) {
    const errors: Errors = {};
    const name = parseUsername(username);
    if (name.status === "error") {
      errors.username = refusalIn(locale, name.message);
    }
    const secret = parsePassword(password);
    if (secret.status === "error") {
      errors.password = refusalIn(locale, secret.message);
    }
    consent.setAsked(true);
    const first = [...Object.keys(errors), ...uncheckedBoxes(consent)][0];
    if (first === undefined) {
      setFound(null);
      return;
    }
    event.preventDefault();
    setFound(errors);
    focusField(form.current, first);
  }

  return (
    <form
      ref={form}
      action={formAction}
      noValidate
      onSubmit={check}
      // React resets a form once its action has run, which would uncheck
      // the boxes; what the form keeps is held in state.
      onReset={(event) => event.preventDefault()}
      className="mt-3.5 flex flex-col gap-4"
    >
      {continueTo !== null && (
        <input type="hidden" name={CONTINUE_PARAM} value={continueTo} />
      )}
      {invited !== null && (
        <input type="hidden" name="invitationToken" value={invited} />
      )}
      <FormField
        label={words.username}
        hint={
          touched.username &&
          !errorFor("username") &&
          parseUsername(username).status === "error"
            ? words.usernameHint
            : undefined
        }
        error={errorFor("username")}
        className={FIELD}
      >
        {(control) => (
          <Input
            {...control}
            name="username"
            required
            value={username}
            onChange={(event) => setUsername(event.target.value)}
            onFocus={() => setTouched((was) => ({ ...was, username: true }))}
            autoComplete="username"
            autoCapitalize="none"
            spellCheck={false}
            className={CONTROL}
          />
        )}
      </FormField>
      <FormField
        label={words.password}
        hint={
          touched.password &&
          !errorFor("password") &&
          parsePassword(password).status === "error"
            ? words.passwordHint
            : undefined
        }
        error={errorFor("password")}
        className={FIELD}
      >
        {(control) => (
          <PasswordInput
            control={control}
            autoComplete="new-password"
            value={password}
            onChange={setPassword}
            onFocus={() => setTouched((was) => ({ ...was, password: true }))}
            words={words}
          />
        )}
      </FormField>
      <ConsentBoxes consent={consent} locale={locale} />
      {error !== null &&
        (error.field === undefined || !shown.includes(error.field)) && (
          <Refusal>{error.message}</Refusal>
        )}
      <Button
        type="submit"
        disabled={pending || redirecting}
        className={`mt-1 ${ACTION}`}
      >
        {pending || redirecting ? words.creating : words.createAccount}
      </Button>
    </form>
  );
}
