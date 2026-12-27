import { useCallback, useEffect, useState } from "react";

import { Button } from "@garam/design/ui/button";

import { me, signOut, type Me } from "./api";
import { Devices } from "./devices";
import type { Words } from "./words";

type State =
  | { at: "loading" }
  | { at: "out" }
  | { at: "in"; me: Me; signOutFailed?: boolean }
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

  const leave = (who: Me) =>
    signOut().then(
      () => setState({ at: "out" }),
      () => setState({ at: "in", me: who, signOutFailed: true }),
    );

  return (
    <main className="flex min-h-dvh flex-col items-center justify-center gap-4 p-4 text-center">
      {state.at === "loading" && (
        <p className="text-muted-foreground">{words.loading}</p>
      )}
      {state.at === "out" && (
        <>
          <p>{words.signedOut}</p>
          <Button asChild>
            <a href="/auth/sign-in">{words.signIn}</a>
          </Button>
        </>
      )}
      {state.at === "in" && (
        <>
          <p>{words.signedIn(state.me.nickname)}</p>
          <Devices words={words} />
          {state.signOutFailed && (
            <p role="alert" className="text-destructive">
              {words.signOutFailed}
            </p>
          )}
          <Button variant="outline" onClick={() => void leave(state.me)}>
            {words.signOut}
          </Button>
        </>
      )}
      {state.at === "unreachable" && (
        <>
          <p role="alert">{words.unreachable}</p>
          <Button
            variant="outline"
            onClick={() => {
              setState({ at: "loading" });
              void read();
            }}
          >
            {words.retry}
          </Button>
        </>
      )}
    </main>
  );
}
