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
import {
  PASSWORD_MIN_LENGTH,
  parsePassword,
} from "@garam/platform-sdk-ts/password-credentials";

import { useHydrated } from "@/hooks/use-hydrated";
import type { Locale } from "@/lib/locale";
import { navigate } from "@/lib/navigate";

import { requestEmailCode, verifyEmailCode, type EmailField } from "../actions";
import { isAddress } from "../address";
import type { SignInKind } from "../kinds";
import { refusalIn } from "../refusal-words";
import { AUTH_WORDS } from "../words";
import { AccountElsewhere } from "./account-elsewhere";
import { AuthTitle } from "./auth-card";
import { ConsentBoxes, uncheckedBoxes, type Consent } from "./consent-boxes";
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

type Errors = Partial<Record<EmailField, string>>;

/**
 * Makes an account with an address, by a code garam mails (garam
 * ADR-0421): the address, password and name, then the code. A right code
 * can find the address has an account already; nothing has changed then,
 * so the form asks before it replaces that account's password, or, where
 * only a provider's accounts have the address, before it makes another
 * account (garam ADR-0462).
 *
 * The password and the name stay in this component's state until the code
 * is spent: no address, storage or cookie holds them, and loading the page
 * again begins again. The script sends the form. Until it runs the button
 * is off, and a form a browser sends by itself is a POST, which shows the
 * page again.
 */
export function EmailRegisterForm({
  header,
  footer,
  consent,
  next,
  locale,
}: {
  header: React.ReactNode;
  footer?: React.ReactNode;
  consent: Consent;
  next: string;
  locale: Locale;
}) {
  const words = AUTH_WORDS[locale];
  const form = useRef<HTMLFormElement>(null);
  const cancel = useRef<HTMLButtonElement>(null);
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [nickname, setNickname] = useState("");
  const [code, setCode] = useState("");
  const [sent, setSent] = useState<{ flow: string; again: boolean } | null>(
    null,
  );
  const [mayResend, setMayResend] = useState(false);
  const [exists, setExists] = useState(false);
  /** How the accounts signed in to by a provider alone are, once known. */
  const [elsewhere, setElsewhere] = useState<SignInKind[] | null>(null);
  const [touched, setTouched] = useState(false);
  const [errors, setErrors] = useState<Errors>({});
  const [refusal, setRefusal] = useState<string | null>(null);
  /** The field to move to once it is drawn. */
  const [focus, setFocus] = useState<{ name: string } | null>(null);
  const [leaving, setLeaving] = useState(false);
  const [pending, startTransition] = useTransition();
  const hydrated = useHydrated();
  const busy = pending || leaving;

  useEffect(() => {
    if (sent === null) return;
    const timer = setTimeout(() => setMayResend(true), SEND_AGAIN_AFTER_MS);
    return () => clearTimeout(timer);
  }, [sent]);
  useEffect(() => {
    if (focus !== null) focusField(form.current, focus.name);
  }, [focus]);
  useEffect(() => {
    // The button takes no focus while the answer is still on its way in.
    if (exists && !busy) cancel.current?.focus();
  }, [exists, busy]);

  function clear() {
    setErrors({});
    setRefusal(null);
  }

  /** Shows a refusal at its field, on the step that holds it. */
  function refused(answer: { message: string; field?: EmailField }) {
    setExists(false);
    setElsewhere(null);
    if (answer.field === undefined) {
      setRefusal(answer.message);
      return;
    }
    setErrors({ [answer.field]: answer.message });
    if (answer.field !== "code") {
      setSent(null);
      // A refusal keeps everything typed but the password.
      if (answer.field === "password") setPassword("");
    }
    setFocus({ name: answer.field });
  }

  function send() {
    clear();
    startTransition(async () => {
      const answer = await requestEmailCode(email);
      if (answer.status === "error") {
        refused(answer);
        return;
      }
      setMayResend(false);
      setCode("");
      setSent((was) => ({ flow: answer.flow, again: was !== null }));
      setFocus({ name: "code" });
    });
  }

  function verify(flow: string, naming: boolean) {
    clear();
    startTransition(async () => {
      const answer = await verifyEmailCode({
        email,
        flow,
        code,
        password,
        ...(naming ? { nickname } : {}),
        ageConfirmed: consent.age,
        ...(elsewhere === null ? {} : { separate: true }),
        next,
      });
      if (answer.status === "redirect") {
        setLeaving(true);
        navigate(answer.to);
      } else if (answer.status === "account_exists") {
        setElsewhere(null);
        setExists(true);
      } else if (answer.status === "account_elsewhere") {
        setElsewhere(answer.accounts);
      } else if (answer.status === "error") {
        refused(answer);
      }
    });
  }

  /** What the first step refuses by itself, all of it at once. */
  function refusals(): Errors {
    const found: Errors = {};
    if (!isAddress(email)) found.email = words.emailRefused;
    const parsed = parsePassword(password);
    if (parsed.status === "error") {
      found.password = refusalIn(locale, parsed.message);
    }
    if (nickname.trim() === "") found.nickname = words.nicknameRefused;
    return found;
  }

  function submit(event: SubmitEvent<HTMLFormElement>) {
    event.preventDefault();
    if (busy) return;
    if (sent !== null) {
      verify(sent.flow, true);
      return;
    }
    const found = refusals();
    const boxes = uncheckedBoxes(consent);
    consent.setAsked(true);
    setErrors(found);
    setRefusal(null);
    const first = [...Object.keys(found), ...boxes][0];
    if (first === undefined) send();
    else setFocus({ name: first });
  }

  if (elsewhere !== null && sent !== null) {
    return (
      <AccountElsewhere
        email={email}
        accounts={elsewhere}
        next={next}
        another={{ make: () => verify(sent.flow, true), busy }}
        locale={locale}
      />
    );
  }

  if (exists && sent !== null) {
    return (
      <>
        <AuthTitle>{words.existsTitle}</AuthTitle>
        <p className="mt-3 font-semibold wrap-anywhere">{email}</p>
        <p role="alert" className="mt-2 text-muted-foreground break-keep">
          {words.existsBody}
        </p>
        <div className="mt-5 flex flex-col gap-3">
          <Button
            type="button"
            disabled={busy}
            onClick={() => verify(sent.flow, false)}
            className={ACTION}
          >
            {busy ? words.changing : words.changeAndSignIn}
          </Button>
          <Button
            ref={cancel}
            type="button"
            variant="outline"
            disabled={busy}
            onClick={() => setExists(false)}
            className={OUTLINE_ACTION}
          >
            {words.cancel}
          </Button>
        </div>
      </>
    );
  }

  return (
    <>
      {sent === null ? (
        header
      ) : (
        <>
          <AuthTitle>{words.checkEmail}</AuthTitle>
          <div role="status" className="mt-3 break-keep">
            <p className="font-semibold wrap-anywhere">{email}</p>
            <p>{sent.again ? words.codeSentAgain : words.codeSent}</p>
          </div>
        </>
      )}
      <form
        ref={form}
        method="post"
        noValidate
        onSubmit={submit}
        className="mt-3.5 flex flex-col gap-4"
      >
        {sent === null ? (
          <>
            <FormField
              label={words.email}
              error={errors.email}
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
            <FormField
              label={words.password}
              // Said from the first press until it is met: taking it
              // away on leaving the field would move what is clicked.
              hint={
                touched &&
                !errors.password &&
                parsePassword(password).status === "error"
                  ? words.passwordHint
                  : undefined
              }
              error={errors.password}
              className={FIELD}
            >
              {(control) => (
                <PasswordInput
                  control={control}
                  autoComplete="new-password"
                  value={password}
                  onChange={setPassword}
                  onFocus={() => setTouched(true)}
                  minLength={PASSWORD_MIN_LENGTH}
                  words={words}
                />
              )}
            </FormField>
            <FormField
              label={words.name}
              error={errors.nickname}
              className={FIELD}
            >
              {(control) => (
                <Input
                  {...control}
                  name="nickname"
                  required
                  maxLength={100}
                  value={nickname}
                  onChange={(event) => setNickname(event.target.value)}
                  autoComplete="name"
                  className={CONTROL}
                />
              )}
            </FormField>
            <ConsentBoxes consent={consent} locale={locale} />
          </>
        ) : (
          <>
            {/* What a password manager keeps the password under. */}
            <input
              type="hidden"
              name="username"
              value={email}
              autoComplete="username"
            />
            <FormField label={words.code} error={errors.code} className={FIELD}>
              {(control) => (
                <Input
                  {...control}
                  name="code"
                  required
                  value={code}
                  onChange={(event) => setCode(event.target.value)}
                  inputMode="numeric"
                  autoComplete="one-time-code"
                  className={`${CONTROL} text-lg tracking-[0.14em] tabular-nums md:text-lg`}
                />
              )}
            </FormField>
          </>
        )}
        {refusal !== null && <Refusal>{refusal}</Refusal>}
        <Button
          type="submit"
          disabled={busy || !hydrated}
          className={`mt-1 ${ACTION}`}
        >
          {sent === null
            ? busy
              ? words.sendingCode
              : words.createAccount
            : busy
              ? words.creating
              : words.confirm}
        </Button>
      </form>
      {sent === null ? (
        footer
      ) : (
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
              clear();
              setSent(null);
              setFocus({ name: "email" });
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
