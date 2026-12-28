import { useCallback, useEffect, useState } from "react";

import { Button } from "@garam/design/ui/button";

import { me, signOut, type Me } from "./api";
import { BIG, Card, Mark } from "./card";
import { forgetAll } from "./device";
import { Devices } from "./devices";
import { Home } from "./home";
import type { Words } from "./words";

type State =
  | { at: "loading" }
  | { at: "out" }
  | { at: "in"; me: Me; account?: string; failed?: "signOut" | "forget" }
  | { at: "unreachable" };

export function App({ words }: { words: Words }) {
  const [state, setState] = useState<State>({ at: "loading" });

  const read = useCallback(
    () =>
      me().then(
        (who) => setState(who ? { at: "in", me: who } : { at: "out" }),
        () => setState({ at: "unreachable" }),
      ),
    [],
  );

  useEffect(() => {
    void read();
  }, [read]);

  const signedOut = useCallback(() => setState({ at: "out" }), []);

  const approved = useCallback(
    (account: string) =>
      setState((now) => (now.at === "in" ? { ...now, account } : now)),
    [],
  );
  // The stream was refused: either this browser was removed, which the
  // devices' screen says, or the sign-in or the server changed.
  const gone = useCallback((why: "removed" | "out") => {
    if (why === "removed") {
      setState((now) => (now.at === "in" ? { at: "in", me: now.me } : now));
      return;
    }
    void me().then(
      (who) => setState({ at: who ? "unreachable" : "out" }),
      () => setState({ at: "unreachable" }),
    );
  }, []);

  // Signed out is said only once this browser's keys are gone.
  const leave = (who: Me) =>
    signOut().then(
      () =>
        forgetAll().then(
          () => {
            signedOut();
            return false;
          },
          () => {
            setState({ at: "in", me: who, failed: "forget" });
            return false;
          },
        ),
      () => {
        setState({ at: "in", me: who, failed: "signOut" });
        return true;
      },
    );

  const failed = state.at === "in" && state.failed && (
    <p role="alert" className="mt-2 text-destructive">
      {state.failed === "forget" ? words.forgetFailed : words.signOutFailed}
    </p>
  );

  if (state.at === "in" && state.account) {
    return (
      <Home
        words={words}
        account={state.account}
        nickname={state.me.nickname}
        onSignOut={() => void leave(state.me)}
        onGone={gone}
      >
        {failed}
      </Home>
    );
  }

  return (
    <main className="flex min-h-dvh flex-col items-center justify-center px-4 py-8 text-center">
      <p className="flex items-center gap-2.25 text-[22px] font-title tracking-[0.02em]">
        <Mark />
        GARAM
      </p>
      {state.at === "loading" && (
        <p className="mt-6 text-muted-foreground">{words.loading}</p>
      )}
      {state.at === "out" && (
        <Card>
          <p>{words.signedOut}</p>
          <Button asChild className={BIG}>
            <a href="/auth/sign-in">{words.signIn}</a>
          </Button>
        </Card>
      )}
      {state.at === "in" && (
        <>
          <Devices
            words={words}
            onSignedOut={signedOut}
            onSignOut={() => leave(state.me)}
            onApproved={approved}
            nickname={state.me.nickname}
          />
          {failed}
        </>
      )}
      {state.at === "unreachable" && (
        <Card>
          <p role="alert">{words.unreachable}</p>
          <Button
            className={BIG}
            onClick={() => {
              setState({ at: "loading" });
              void read();
            }}
          >
            {words.retry}
          </Button>
        </Card>
      )}
      <a
        className="mt-8 text-xs text-muted-foreground underline underline-offset-4"
        href={words.privacyAt}
        target="_blank"
        rel="noreferrer"
      >
        {words.privacy}
      </a>
    </main>
  );
}
