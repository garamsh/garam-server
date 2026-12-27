"use client";

import {
  type SubmitEvent,
  useEffect,
  useRef,
  useState,
  useTransition,
} from "react";

import { FormField } from "@garam/design/components/form-field";
import { Refusal } from "@garam/design/components/refusal";
import { Button } from "@garam/design/ui/button";
import { Input } from "@garam/design/ui/input";
import { DEFAULT_RETURN_PATH } from "@garam/platform-sdk-ts/return-path";

import { useHydrated } from "@/hooks/use-hydrated";
import type { Locale } from "@/lib/locale";
import { navigate } from "@/lib/navigate";

import { type EmailField, requestEmailCode, verifyEmailCode } from "../actions";
import { AUTH_WORDS } from "../words";
import { AccountElsewhere } from "./account-elsewhere";
import { useTakeCard } from "./auth-card";
import { ConsentBoxes, uncheckedBoxes, useConsent } from "./consent-boxes";
import { focusField } from "./fields";
import { PasswordInput } from "./password-input";

/** How long after a code is sent another can be asked for. */
const SEND_AGAIN_AFTER_MS = 30_000;

/**
 * Replaces a forgotten password by a code garam mails (garam ADR-0421):
 * the address, then the code with a new password.
 *
 * A right code can find that the address has no account. Nothing has
 * changed then and the code is still good, so the form keeps what was
 * typed, says so and asks: an account is made only with a name, the age
 * it takes and the terms agreed to. An address that only a provider's
 * accounts have ends in a card that says so (garam ADR-0462).
 *
 * The `flow` the code is good with is held in this component alone, so
 * loading the page again begins again. `providers` are the buttons on the
 * page, which somebody who signed up with one is pointed to.
 *
 * The script sends the form. Until it runs the button is off, and a form
 * a browser sends by itself is a POST, which shows the page again: what
 * was typed is in no address.
 */
export function EmailCodeForm({
  next,
  providers,
  onBack,
  locale,
}: {
  next: string | null;
  providers: readonly string[];
  onBack?: () => void;
  locale: Locale;
}) {
  const words = AUTH_WORDS[locale];
  const form = useRef<HTMLFormElement>(null);
  const takeCard = useTakeCard();
  const cancel = useRef<HTMLButtonElement>(null);
  const [nickname, setNickname] = useState("");
  const [email, setEmail] = useState("");
  const [sent, setSent] = useState<{ flow: string; again: boolean } | null>(
    null,
  );
  const [mayResend, setMayResend] = useState(false);
  const [found, setFound] = useState<"exists" | "absent" | null>(null);
  const [nameRefused, setNameRefused] = useState(false);
  const consent = useConsent();
  const [error, setError] = useState<{
    message: string;
    field?: EmailField;
  } | null>(null);
  const [leaving, setLeaving] = useState(false);
  const [pending, startTransition] = useTransition();
  const hydrated = useHydrated();
  const busy = pending || leaving;

  useEffect(() => {
    if (sent === null) return;
    if (sent.again) focusField(form.current, "code");
    const timer = setTimeout(() => setMayResend(true), SEND_AGAIN_AFTER_MS);
    return () => clearTimeout(timer);
  }, [sent]);

  // Each step, question and refused field takes the focus the control
  // before it held.
  const step = sent === null ? "address" : "code";
  useEffect(() => {
    focusField(form.current, step === "code" ? "code" : "email");
  }, [step]);
  useEffect(() => {
    if (found === "absent") focusField(form.current, "nickname");
  }, [found]);
  useEffect(() => {
    // The button takes no focus while the answer is still on its way in.
    if (found === "exists" && !busy) cancel.current?.focus();
  }, [found, busy]);
  useEffect(() => {
    if (error?.field !== undefined) focusField(form.current, error.field);
  }, [error]);

  function send() {
    setError(null);
    startTransition(async () => {
      const answer = await requestEmailCode(email);
      if (answer.status === "error") {
        setError(answer);
        // The field an address is refused at is the first step's.
        if (answer.field === "email") firstStep();
        return;
      }
      setMayResend(false);
      setSent((was) => ({ flow: answer.flow, again: was !== null }));
    });
  }

  function verify(naming: boolean) {
    if (sent === null || form.current === null) return;
    const typed = new FormData(form.current);
    setError(null);
    startTransition(async () => {
      const answer = await verifyEmailCode({
        email,
        flow: sent.flow,
        code: String(typed.get("code")),
        password: String(typed.get("password")),
        ...(naming ? { nickname } : {}),
        ageConfirmed: consent.age,
        next,
      });
      switch (answer.status) {
        case "redirect":
          setLeaving(true);
          navigate(answer.to);
          return;
        case "account_exists":
          setFound("exists");
          return;
        case "account_absent":
          setFound("absent");
          return;
        case "account_elsewhere":
          takeCard(
            <AccountElsewhere
              email={email}
              accounts={answer.accounts}
              next={next ?? DEFAULT_RETURN_PATH}
              locale={locale}
            />,
          );
          return;
        case "error":
          setFound((was) => (was === "exists" ? null : was));
          if (answer.field === "nickname") setNameRefused(true);
          setError(answer);
      }
    });
  }

  function submit(event: SubmitEvent<HTMLFormElement>) {
    event.preventDefault();
    if (busy || found === "exists") return;
    const naming = found === "absent";
    if (naming && nickname.trim() === "") {
      setError({ message: words.nicknameRefused, field: "nickname" });
      return;
    }
    const unchecked = naming ? uncheckedBoxes(consent)[0] : undefined;
    if (unchecked !== undefined) {
      consent.setAsked(true);
      focusField(form.current, unchecked);
      return;
    }
    if (sent === null) send();
    else verify(naming);
  }

  /** Back to the address, with nothing left of what a code found. */
  function firstStep() {
    setSent(null);
    setFound(null);
    setNameRefused(false);
  }

  function startOver() {
    firstStep();
    setError(null);
  }

  const errorFor = (field: EmailField) =>
    error?.field === field ? error.message : undefined;
  const named = [
    providers.includes("google") ? "Google" : null,
    providers.includes("apple") ? "Apple" : null,
  ].filter((name) => name !== null);

  const nameField = (
    <FormField label={words.name} error={errorFor("nickname")}>
      {(control) => (
        <Input
          {...control}
          name="nickname"
          required
          maxLength={100}
          value={nickname}
          onChange={(event) => setNickname(event.target.value)}
          autoComplete="name"
          className="h-10 pointer-coarse:h-11"
        />
      )}
    </FormField>
  );

  return (
    <form
      ref={form}
      method="post"
      onSubmit={submit}
      className="flex w-full flex-col gap-4"
    >
      {sent === null ? (
        <>
          <FormField label={words.email} error={errorFor("email")}>
            {(control) => (
              <Input
                {...control}
                name="email"
                type="email"
                required
                value={email}
                onChange={(event) => setEmail(event.target.value)}
                autoComplete="email"
                className="h-10 pointer-coarse:h-11"
              />
            )}
          </FormField>
        </>
      ) : (
        <>
          <div
            role="status"
            className="flex flex-col gap-1 text-pretty break-keep"
          >
            <p>{sent.again ? words.codeSentAgain : words.codeSent}</p>
            {named.length > 0 && (
              <p className="text-muted-foreground">
                {words.providerInstead(
                  named.length === 2 ? words.googleOrApple : named[0],
                )}
              </p>
            )}
          </div>
          {/* What a password manager keeps the new password under. */}
          <input
            type="hidden"
            name="username"
            value={email}
            autoComplete="username"
          />
          <FormField label={words.code} error={errorFor("code")}>
            {(control) => (
              <Input
                {...control}
                name="code"
                required
                inputMode="numeric"
                autoComplete="one-time-code"
                className="h-10 pointer-coarse:h-11"
              />
            )}
          </FormField>
          <FormField
            label={words.newPassword}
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
          {found === "absent" && (
            <p role="alert" className="text-pretty break-keep">
              {words.accountAbsent}
            </p>
          )}
          {(found === "absent" || nameRefused) && nameField}
          {found === "absent" && (
            <ConsentBoxes consent={consent} locale={locale} />
          )}
        </>
      )}
      {error !== null && error.field === undefined && (
        <Refusal>{error.message}</Refusal>
      )}
      {found === "exists" ? (
        <div className="flex flex-col gap-3">
          <p role="alert" className="text-pretty break-keep">
            {words.accountExists}
          </p>
          <Button
            type="button"
            disabled={busy}
            onClick={() => verify(false)}
            className="h-10 w-full pointer-coarse:h-11"
          >
            {busy ? words.changing : words.changeAndSignIn}
          </Button>
          <Button
            ref={cancel}
            type="button"
            variant="outline"
            disabled={busy}
            onClick={() => setFound(null)}
            className="h-10 w-full pointer-coarse:h-11"
          >
            {words.cancel}
          </Button>
        </div>
      ) : (
        <Button
          type="submit"
          disabled={busy || !hydrated}
          className="mt-1 h-10 w-full pointer-coarse:h-11"
        >
          {submitLabel()}
        </Button>
      )}
      <div className="flex flex-wrap justify-between gap-x-4">
        {sent !== null && found !== "exists" && (
          <>
            <Button
              type="button"
              variant="link"
              disabled={!mayResend || busy}
              onClick={send}
              className="px-0 pointer-coarse:h-11"
            >
              {words.sendAgain}
            </Button>
            <Button
              type="button"
              variant="link"
              disabled={busy}
              onClick={startOver}
              className="px-0 pointer-coarse:h-11"
            >
              {words.otherEmail}
            </Button>
          </>
        )}
        {sent === null && onBack !== undefined && (
          <Button
            type="button"
            variant="link"
            disabled={busy}
            onClick={onBack}
            className="px-0 pointer-coarse:h-11"
          >
            {words.backToSignIn}
          </Button>
        )}
      </div>
    </form>
  );

  function submitLabel(): string {
    if (sent === null) return busy ? words.sendingCode : words.sendCode;
    if (found === "absent") {
      return busy ? words.creating : words.createAccount;
    }
    return busy ? words.changing : words.changeAndSignIn;
  }
}
