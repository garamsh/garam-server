"use client";

import { useRouter } from "next/navigation";
import { useEffect, useRef, useState, useTransition } from "react";

import { Refusal } from "@garam/design/components/refusal";
import { Button } from "@garam/design/ui/button";
import {
  RETURN_PARAM,
  SIGN_IN_METHODS_PATH,
  withReturnPath,
} from "@garam/platform-sdk-ts/return-path";

import type { Locale } from "@/lib/locale";
import { navigate } from "@/lib/navigate";

import { addHeldSignIn, removeSignIn, type ChangeOutcome } from "../actions";
import type { SignInWay } from "../api/sign-in-ways";
import {
  isKnown,
  isProvider,
  nameOf,
  OFFERED,
  withAny,
  type OfferedKind,
  type ProviderKind,
  type SignInKind,
} from "../kinds";
import { AUTH_WORDS } from "../words";
import { AuthTitle } from "./auth-card";
import { EmailAddForm } from "./email-add-form";
import { ACTION, OUTLINE_ACTION } from "./fields";
import { LAPSED, ProviderOutcome } from "./provider-outcome";
import { WayIcon } from "./way-icon";

/** Where the console shows the account, below this site. */
const ACCOUNT_PATH = "/console/account";

/** A sign-in proven at a provider, which waits for the press that adds it. */
export type Asking = {
  kind: ProviderKind;
  /** The name the provider gave. */
  person?: string;
  expiresAt: string;
  /** Where its login was going, where that was not this page. */
  landing: string | null;
};

/** What the page shows. The list is where every other one ends. */
export type MethodsView =
  | { name: "list"; said?: string; outcome?: unknown }
  | ({ name: "ask" } & Asking)
  | { name: "email" }
  | { name: "remove"; kind: SignInKind }
  // Why nothing can be done now.
  | { name: "other"; kind: SignInKind }
  | { name: "recent" }
  | { name: "mismatch"; kind: OfferedKind }
  | { name: "elsewhere"; kind: SignInKind };

/**
 * The ways somebody signs in, added and taken off one at a time (garam
 * ADR-0462 decision 5). `opened` is what the page's address opens it on;
 * nothing is changed without a press here, whatever the address says.
 * `changeableFor` is how many milliseconds this sign-in may still change
 * them, past which a press leads to signing in again. `kept` is the
 * part of the page's query that names the accounts, carried to every
 * address the page leads to or back from.
 */
export function SignInMethods({
  account,
  ways,
  address,
  hasPassword,
  providers,
  changeableFor,
  opened,
  kept = {},
  locale,
}: {
  account: { grn: string; nickname: string };
  ways: SignInWay[];
  address?: string;
  hasPassword: boolean;
  /** The ways this garam has turned on. */
  providers: readonly string[];
  changeableFor: number;
  opened: MethodsView;
  kept?: { shown?: string; account?: string };
  locale: Locale;
}) {
  const words = AUTH_WORDS[locale];
  const router = useRouter();
  const screen = useRef<HTMLDivElement>(null);
  const [view, setView] = useState(opened);
  const [refusal, setRefusal] = useState<string | null>(null);
  const [leaving, setLeaving] = useState(false);
  const [pending, startTransition] = useTransition();
  const busy = pending || leaving;

  // Counted from when the time left was read, by a clock nobody sets.
  const readAt = useRef(0);
  useEffect(() => {
    readAt.current = performance.now();
  }, [changeableFor]);

  // The control that led to a screen is gone, so the screen takes its
  // focus; the address form has a field that does.
  const shown = useRef(view);
  useEffect(() => {
    if (shown.current === view) return;
    shown.current = view;
    if (view.name !== "email") screen.current?.focus();
  }, [view]);

  const has = (kind: SignInKind) => ways.some((way) => way.kind === kind);
  const named = (kind: SignInKind) => ({
    name: nameOf(kind, locale),
    by: withAny([kind], locale),
  });

  /** The page's address, opened on `query`. */
  function at(query: Record<string, string> = {}): string {
    const all = String(new URLSearchParams({ ...query, ...kept }));
    return all === "" ? SIGN_IN_METHODS_PATH : `${SIGN_IN_METHODS_PATH}?${all}`;
  }

  function show(next: MethodsView) {
    setRefusal(null);
    setView(next);
  }

  /** The list, read again, at the page's address without a question. */
  function list(told: { said?: string; outcome?: unknown } = {}) {
    show({ name: "list", ...told });
    router.replace(at());
    router.refresh();
  }

  function leave(to: string) {
    setLeaving(true);
    navigate(to);
  }

  /** Signs in again and comes back to the page, at `back`. */
  function signInAgain(back = at()) {
    leave(`${withReturnPath("/login", back)}&again=1`);
  }

  /** Whether this sign-in may still change the ways; if not, renews it. */
  function changeable(back?: string): boolean {
    if (performance.now() - readAt.current < changeableFor) return true;
    signInAgain(back);
    return false;
  }

  function add(asking: Asking) {
    setRefusal(null);
    startTransition(async () => {
      const outcome = await addHeldSignIn(account.grn, {
        kind: asking.kind,
        expiresAt: asking.expiresAt,
      });
      if (outcome.status === "done" && asking.landing !== null) {
        leave(asking.landing);
      } else {
        added(
          outcome,
          asking.kind,
          // One proven to be added here is good for this sign-in alone.
          asking.landing === null ? at() : at({ add: asking.kind }),
        );
      }
    });
  }

  /** Shows what came of adding `kind`; `back` is where a new sign-in returns. */
  function added(outcome: ChangeOutcome, kind: OfferedKind, back: string) {
    switch (outcome.status) {
      case "done":
        return list({ said: words.added(named(kind)) });
      case "sign_in_again":
        return signInAgain(back);
      case "way_elsewhere":
        return show({ name: "elsewhere", kind });
      case "account_changed":
        return router.refresh();
      case "not_this_account":
        return show({ name: "mismatch", kind });
      case "gone":
        return list({ outcome: LAPSED });
      case "error":
        return setRefusal(outcome.message);
      default:
        return list();
    }
  }

  function remove(kind: SignInKind) {
    setRefusal(null);
    startTransition(async () => {
      const outcome = await removeSignIn(account.grn, kind);
      switch (outcome.status) {
        case "done":
          return list({ said: words.removed(named(kind)) });
        case "sign_in_again":
          return signInAgain(at({ remove: kind }));
        case "account_changed":
          return router.refresh();
        case "sign_in_other_way":
          return show({ name: "other", kind });
        case "way_added_recently":
          return show({ name: "recent" });
        case "error":
          return setRefusal(outcome.message);
        default:
          return list();
      }
    });
  }

  function askRemove(kind: SignInKind) {
    const current = ways.some((way) => way.kind === kind && way.current);
    if (current) show({ name: "other", kind });
    else if (changeable(at({ remove: kind }))) show({ name: "remove", kind });
  }

  const refused = refusal !== null && (
    <div className="mt-4">
      <Refusal>{refusal}</Refusal>
    </div>
  );
  const cancel = (onClick: () => void) => (
    <Button
      type="button"
      variant="outline"
      disabled={busy}
      onClick={onClick}
      className={`mt-3 ${OUTLINE_ACTION}`}
    >
      {words.cancel}
    </Button>
  );

  return (
    <div ref={screen} tabIndex={-1} className="outline-none">
      {content()}
    </div>
  );

  function content() {
    switch (view.name) {
      case "ask": {
        const { kind, person, landing } = view;
        return (
          <>
            <AuthTitle>
              {words.askAdd({ ...named(kind), account: account.nickname })}
            </AuthTitle>
            <p className="mt-2 text-muted-foreground wrap-anywhere break-keep">
              {person === undefined
                ? words.askNameless(named(kind))
                : words.askWhose({ ...named(kind), person })}
            </p>
            {refused}
            <Button
              type="button"
              disabled={busy}
              onClick={() => add(view)}
              className={`mt-5 ${ACTION}`}
            >
              {busy ? words.adding : words.add}
            </Button>
            {cancel(() => (landing === null ? list() : leave(landing)))}
          </>
        );
      }
      case "email":
        return (
          <EmailAddForm
            account={account.grn}
            address={address ?? ""}
            hasPassword={hasPassword}
            onOutcome={(outcome) =>
              added(outcome, "email", at({ add: "email" }))
            }
            onCancel={() => list()}
            locale={locale}
          />
        );
      case "remove": {
        const { kind } = view;
        return (
          <>
            <AuthTitle>{words.askRemove(named(kind))}</AuthTitle>
            <p className="mt-2 text-muted-foreground wrap-anywhere">
              {words.account(account.nickname)}
            </p>
            <p className="mt-2 text-muted-foreground break-keep">
              {(losesPassword(kind)
                ? words.removeWithPassword
                : words.removeBody)(named(kind))}
            </p>
            {refused}
            <Button
              type="button"
              variant="destructive"
              disabled={busy}
              onClick={() => remove(kind)}
              className={`mt-5 ${ACTION} ${SOLID_DANGER}`}
            >
              {busy ? words.removing : words.remove}
            </Button>
            {cancel(() => list())}
          </>
        );
      }
      case "other": {
        const { kind } = view;
        return (
          <>
            <AuthTitle>{words.cannotRemove}</AuthTitle>
            <p className="mt-2 text-muted-foreground break-keep">
              {words.otherWay(named(kind))}
            </p>
            <Button
              type="button"
              disabled={busy}
              onClick={() => signInAgain(at({ remove: kind }))}
              className={`mt-5 ${ACTION}`}
            >
              {words.signInAgain}
            </Button>
            {cancel(() => list())}
          </>
        );
      }
      case "mismatch": {
        const { kind } = view;
        return (
          <>
            <AuthTitle>{words.notThisAccount}</AuthTitle>
            <p className="mt-2 text-muted-foreground break-keep">
              {words.sameEmailAccount}
            </p>
            <Button
              type="button"
              disabled={busy}
              onClick={() => {
                const query = new URLSearchParams({
                  add: kind,
                  ...(kept.account !== undefined && { account: kept.account }),
                });
                signInAgain(`${SIGN_IN_METHODS_PATH}?${query}`);
              }}
              className={`mt-5 ${ACTION}`}
            >
              {words.signInAgain}
            </Button>
            {cancel(() => list())}
          </>
        );
      }
      case "recent":
        return (
          <Stop
            title={words.cannotRemove}
            text={words.addedRecently}
            button={words.confirm}
            onClick={() => list()}
          />
        );
      case "elsewhere":
        return (
          <Stop
            title={words.cannotAdd}
            text={
              view.kind === "email"
                ? words.emailElsewhere
                : words.wayElsewhere(named(view.kind))
            }
            button={words.backToWays}
            onClick={() => list()}
          />
        );
      case "list":
        return methods(view);
    }
  }

  /** Whether taking `kind` off leaves nothing the password is for. */
  function losesPassword(kind: SignInKind): boolean {
    return (
      (kind === "email" && !has("username")) ||
      (kind === "username" && !has("email"))
    );
  }

  function methods({ said, outcome }: { said?: string; outcome?: unknown }) {
    const kinds: SignInKind[] = [
      ...OFFERED.filter((kind) => has(kind) || providers.includes(kind)),
      ...ways
        .map((way) => way.kind)
        .filter((kind) => !OFFERED.some((offered) => offered === kind)),
    ];
    return (
      <>
        <AuthTitle>{words.ways}</AuthTitle>
        <p className="mt-2 text-muted-foreground wrap-anywhere">
          {words.account(account.nickname)}
        </p>
        <div className="mt-3.5 empty:hidden">
          {said !== undefined && <p role="status">{said}</p>}
          <ProviderOutcome code={outcome} locale={locale} />
        </div>
        <ul className="mt-4 divide-y border-y">
          {kinds.map((kind) => (
            <li key={kind} className="flex min-h-14 items-center gap-3 py-2">
              <span className="grid size-6 shrink-0 place-items-center">
                <WayIcon kind={kind} />
              </span>
              <span className="min-w-0 flex-1 text-name font-medium wrap-anywhere">
                {nameOf(kind, locale)}
              </span>
              {has(kind)
                ? ways.length > 1 &&
                  isKnown(kind) && (
                    <Button
                      type="button"
                      variant="outline"
                      disabled={busy}
                      aria-label={words.removeNamed(named(kind))}
                      onClick={() => askRemove(kind)}
                      className={ROW_ACTION}
                    >
                      {words.remove}
                    </Button>
                  )
                : addButton(kind)}
            </li>
          ))}
        </ul>
        {ways.length === 1 && (
          <p className="mt-3 text-xs leading-[18px] text-muted-foreground break-keep">
            {words.onlyWay}
          </p>
        )}
        <p className="mt-5 text-center">
          {/* The console's own page, which the proxy sends it on to. */}
          <a
            href={accountAddress(kept.account)}
            className="underline underline-offset-4"
          >
            {words.backToAccount}
          </a>
        </p>
      </>
    );
  }

  function addButton(kind: SignInKind) {
    const button = {
      variant: "outline" as const,
      disabled: busy,
      "aria-label": words.addNamed(named(kind)),
      className: ROW_ACTION,
    };
    if (!isProvider(kind)) {
      return (
        <Button
          {...button}
          type="button"
          onClick={() => {
            if (changeable(at({ add: "email" }))) show({ name: "email" });
          }}
        >
          {words.add}
        </Button>
      );
    }
    return (
      // Posted by the browser itself, as a provider's way in is, which
      // garam takes from its own page alone.
      <form
        method="post"
        action={`/api/v1/auth/login/${kind}`}
        onSubmit={(event) => {
          if (!changeable()) event.preventDefault();
        }}
      >
        <input type="hidden" name={RETURN_PARAM} value={at({ add: kind })} />
        <input type="hidden" name="add" value="true" />
        <Button {...button} type="submit">
          {words.add}
        </Button>
      </form>
    );
  }
}

/** The account screen, with the account the app named. */
function accountAddress(account: string | undefined): string {
  return account === undefined
    ? ACCOUNT_PATH
    : `${ACCOUNT_PATH}?${new URLSearchParams({ account })}`;
}

/** A row's button: the card's outline at a row's height. */
const ROW_ACTION =
  "h-8 border-border px-3.5 dark:border-border dark:bg-transparent pointer-coarse:h-11";

/** The one press that takes something away, filled as the card's others. */
const SOLID_DANGER =
  "bg-destructive text-background hover:bg-destructive/90 dark:bg-destructive dark:hover:bg-destructive/90";

/** A screen that says why something cannot be done, with one way on. */
function Stop({
  title,
  text,
  button,
  onClick,
}: {
  title: string;
  text: string;
  button: string;
  onClick: () => void;
}) {
  return (
    <>
      <AuthTitle>{title}</AuthTitle>
      <p className="mt-2 text-muted-foreground break-keep">{text}</p>
      <Button type="button" onClick={onClick} className={`mt-5 ${ACTION}`}>
        {button}
      </Button>
    </>
  );
}
