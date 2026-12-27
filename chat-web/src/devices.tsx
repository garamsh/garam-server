// What a signed-in browser shows of the owner's devices: how to approve
// this one, the two numbers, and where it stands. Where the server has
// no remote devices it shows nothing.

import { useCallback, useEffect, useRef, useState } from "react";

import { Button } from "@garam/design/ui/button";
import { Input } from "@garam/design/ui/input";
import { Refusal } from "@garam/remote-ts/refusal";

import { NotTaken } from "./device";
import { join, standing } from "./join";
import { Answered, remoteState } from "./relay";
import type { Words } from "./words";

type Shown =
  | { at: "checking" }
  | { at: "off" }
  | { at: "waiting"; qr: boolean }
  | { at: "number"; first: string; answer: (second: string) => void }
  | { at: "confirming" }
  | { at: "approved" }
  | { at: "stale" }
  | { at: "newList" }
  | { at: "unreachable" }
  | { at: "failed"; reason: string };

/** A name to tell this browser by on the other devices. */
export function browserName(agent: string): string {
  const of = (names: [string, RegExp][]) =>
    names.find(([, pattern]) => pattern.test(agent))?.[0];
  const browser = of([
    ["Edge", /Edg\//],
    ["Firefox", /Firefox\/|FxiOS/],
    ["Chrome", /Chrome\/|CriOS/],
    ["Safari", /Safari\//],
  ]);
  const system = of([
    ["iOS", /iPhone|iPad/],
    ["Android", /Android/],
    ["Windows", /Windows/],
    ["macOS", /Mac OS X/],
    ["Linux", /Linux/],
  ]);
  return [browser ?? "Browser", system].filter(Boolean).join(", ");
}

export function Devices({
  words,
  onSignedOut,
}: {
  words: Words;
  onSignedOut: () => void;
}) {
  const [shown, setShown] = useState<Shown>({ at: "checking" });
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    const leaving = new AbortController();
    const show = (next: Shown) => {
      if (!leaving.signal.aborted) setShown(next);
    };
    const run = async () => {
      const state = await remoteState();
      if (!state) return show({ at: "off" });
      const stands = await standing(state);
      // A removed browser's session stays claimed by the device it was.
      if (stands === "removed") return show({ at: "stale" });
      if (stands === "newList") return show({ at: "newList" });
      if (stands === "new") {
        await join(
          state,
          browserName(navigator.userAgent),
          {
            waiting: (qr) => show({ at: "waiting", qr }),
            number: (first) =>
              new Promise((answer) => show({ at: "number", first, answer })),
            confirm: () => show({ at: "confirming" }),
          },
          leaving.signal,
        );
      }
      show({ at: "approved" });
    };
    run().catch((error: unknown) => {
      if (leaving.signal.aborted) return;
      if (error instanceof Answered && error.status === 401) {
        return onSignedOut();
      }
      // Another tab was approved: this one looks at where it stands.
      if (error instanceof NotTaken && error.reason === "held") {
        return setAttempt((n) => n + 1);
      }
      if (!(error instanceof Refusal || error instanceof NotTaken)) {
        return show({ at: "unreachable" });
      }
      // A new list is told of with nothing to press (spec 5.8).
      show(
        error.reason === "new_list"
          ? { at: "newList" }
          : { at: "failed", reason: error.reason },
      );
    });
    return () => leaving.abort();
  }, [attempt, onSignedOut]);

  const again = useCallback(() => {
    setShown({ at: "checking" });
    setAttempt((n) => n + 1);
  }, []);

  if (shown.at === "off") return null;
  return (
    <section className="flex w-full max-w-sm flex-col items-center gap-3">
      {shown.at === "checking" && (
        <p className="text-muted-foreground">{words.loading}</p>
      )}
      {shown.at === "waiting" && (
        <>
          <p>{words.approve}</p>
          {shown.qr && <p role="alert">{words.chooseNumbers}</p>}
        </>
      )}
      {shown.at === "number" && (
        <SecondNumber words={words} first={shown.first} answer={shown.answer} />
      )}
      {shown.at === "confirming" && <p>{words.confirm}</p>}
      {shown.at === "approved" && <p>{words.approved}</p>}
      {shown.at === "stale" && <p role="alert">{words.stale}</p>}
      {shown.at === "newList" && <p role="alert">{words.newList}</p>}
      {shown.at === "unreachable" && (
        <>
          <p role="alert">{words.unreachable}</p>
          <Button variant="outline" onClick={again}>
            {words.retry}
          </Button>
        </>
      )}
      {shown.at === "failed" && (
        <>
          <p role="alert">
            {shown.reason === "number"
              ? words.wrongNumber
              : shown.reason === "tries"
                ? words.tooMany
                : shown.reason === "older"
                  ? words.olderList
                  : shown.reason === "ended"
                    ? words.ended
                    : words.notApproved}
          </p>
          <Button variant="outline" onClick={again}>
            {words.retry}
          </Button>
        </>
      )}
    </section>
  );
}

function SecondNumber({
  words,
  first,
  answer,
}: {
  words: Words;
  first: string;
  answer: (second: string) => void;
}) {
  const typed = useRef<HTMLInputElement>(null);
  return (
    <form
      className="flex w-full flex-col items-center gap-3"
      onSubmit={(event) => {
        event.preventDefault();
        answer(typed.current!.value);
      }}
    >
      <p>{words.typeThere}</p>
      <p className="font-mono text-3xl tracking-widest">{first}</p>
      <label htmlFor="second">{words.typeHere}</label>
      <Input
        id="second"
        ref={typed}
        inputMode="numeric"
        autoComplete="off"
        maxLength={6}
        required
        className="text-center"
      />
      <Button type="submit">{words.check}</Button>
    </form>
  );
}
