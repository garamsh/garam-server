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

import { useHydrated } from "@/hooks/use-hydrated";
import type { Locale } from "@/lib/locale";

import {
  addEmailSignIn,
  requestEmailCode,
  type ChangeOutcome,
  type EmailField,
} from "../actions";
import { AUTH_WORDS } from "../words";
import { AuthTitle } from "./auth-card";
import {
  ACTION,
  CONTROL,
  FIELD,
  focusField,
  OUTLINE_ACTION,
  TEXT_ACTION,
} from "./fields";
import { PasswordInput } from "./password-input";

/** How long after a code is sent another can be asked for. */
const SEND_AGAIN_AFTER_MS = 30_000;

/**
 * Adds an address to the account by a code garam mails to it (garam
 * ADR-0462 decision 6): the address, `address` filled in, then the code,
 * with a password where the account has none. `onOutcome` takes what is
 * not about a field here.
 */
export function EmailAddForm({
  account,
  address,
  hasPassword,
  onOutcome,
  onCancel,
  locale,
}: {
  /** The GRN of the account it is added to. */
  account: string;
  address: string;
  hasPassword: boolean;
  onOutcome: (outcome: Exclude<ChangeOutcome, { status: "error" }>) => void;
  onCancel: () => void;
  locale: Locale;
}) {
  const words = AUTH_WORDS[locale];
  const form = useRef<HTMLFormElement>(null);
  const [email, setEmail] = useState(address);
  const [sent, setSent] = useState<{ flow: string; again: boolean } | null>(
    null,
  );
  const [mayResend, setMayResend] = useState(false);
  const [error, setError] = useState<{
    message: string;
    field?: EmailField;
  } | null>(null);
  const [busy, startTransition] = useTransition();
  const hydrated = useHydrated();

  useEffect(() => {
    focusField(form.current, sent === null ? "email" : "code");
    if (sent === null) return;
    const timer = setTimeout(() => setMayResend(true), SEND_AGAIN_AFTER_MS);
    return () => clearTimeout(timer);
  }, [sent]);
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
        if (answer.field === "email") setSent(null);
        return;
      }
      setMayResend(false);
      setSent((was) => ({ flow: answer.flow, again: was !== null }));
    });
  }

  function add(flow: string, typed: FormData) {
    setError(null);
    startTransition(async () => {
      const answer = await addEmailSignIn(account, {
        email,
        flow,
        code: String(typed.get("code")),
        ...(hasPassword ? {} : { password: String(typed.get("password")) }),
      });
      if (answer.status === "error") setError(answer);
      else onOutcome(answer);
    });
  }

  function submit(event: SubmitEvent<HTMLFormElement>) {
    event.preventDefault();
    if (busy) return;
    if (sent === null) send();
    else add(sent.flow, new FormData(event.currentTarget));
  }

  const errorFor = (field: EmailField) =>
    error?.field === field ? error.message : undefined;

  return (
    <>
      <AuthTitle>{sent === null ? words.addEmail : words.checkEmail}</AuthTitle>
      {sent !== null && (
        <div role="status" className="mt-3 break-keep">
          <p className="font-semibold wrap-anywhere">{email}</p>
          <p>{sent.again ? words.codeSentAgain : words.codeSent}</p>
        </div>
      )}
      <form
        ref={form}
        method="post"
        noValidate
        onSubmit={submit}
        className="mt-4 flex flex-col gap-4"
      >
        {sent === null ? (
          <FormField
            label={words.email}
            error={errorFor("email")}
            className={FIELD}
          >
            {(control) => (
              <Input
                {...control}
                name="email"
                type="email"
                required
                value={email}
                onChange={(event) => setEmail(event.target.value)}
                autoComplete="email"
                className={CONTROL}
              />
            )}
          </FormField>
        ) : (
          <>
            <FormField
              label={words.code}
              error={errorFor("code")}
              className={FIELD}
            >
              {(control) => (
                <Input
                  {...control}
                  name="code"
                  required
                  inputMode="numeric"
                  autoComplete="one-time-code"
                  className={`${CONTROL} text-lg tracking-[0.14em] tabular-nums md:text-lg`}
                />
              )}
            </FormField>
            {!hasPassword && (
              <>
                {/* What a password manager keeps the password under. */}
                <input
                  type="hidden"
                  name="username"
                  value={email}
                  autoComplete="username"
                />
                <FormField
                  label={words.newPassword}
                  hint={errorFor("password") ? undefined : words.passwordHint}
                  error={errorFor("password")}
                  className={FIELD}
                >
                  {(control) => (
                    <PasswordInput
                      control={control}
                      autoComplete="new-password"
                      words={words}
                    />
                  )}
                </FormField>
              </>
            )}
          </>
        )}
        {error !== null && error.field === undefined && (
          <Refusal>{error.message}</Refusal>
        )}
        <Button
          type="submit"
          disabled={busy || !hydrated}
          className={`mt-1 ${ACTION}`}
        >
          {sent === null
            ? busy
              ? words.sendingCode
              : words.sendCode
            : busy
              ? words.adding
              : words.addEmail}
        </Button>
        {sent === null && (
          <Button
            type="button"
            variant="outline"
            disabled={busy}
            onClick={onCancel}
            className={`-mt-1 ${OUTLINE_ACTION}`}
          >
            {words.cancel}
          </Button>
        )}
      </form>
      {sent !== null && (
        <div className="mt-3.5 flex flex-wrap justify-between gap-x-4">
          <Button
            type="button"
            variant="link"
            disabled={!mayResend || busy}
            onClick={send}
            className={TEXT_ACTION}
          >
            {words.sendAgain}
          </Button>
          <Button
            type="button"
            variant="link"
            disabled={busy}
            onClick={() => {
              setError(null);
              setSent(null);
            }}
            className={TEXT_ACTION}
          >
            {words.otherEmail}
          </Button>
        </div>
      )}
    </>
  );
}
