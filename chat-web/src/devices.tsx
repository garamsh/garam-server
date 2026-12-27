// What a signed-in browser shows before the chat: how to approve this
// one, the code or the two numbers, and where it stands. Under each is
// the account, with its sign-out. Where the server has no remote devices
// the account is all there is.

import { useCallback, useEffect, useRef, useState } from "react";

import { Laptop, LoaderCircle, Smartphone } from "lucide-react";

import { Button } from "@garam/design/ui/button";
import { Refusal } from "@garam/remote-ts/refusal";

import { BIG, BUTTON, Card, OUTLINE } from "./card";
import { NotTaken } from "./device";
import { CANCELLED, join, standing, type Listed } from "./join";
import { Qr } from "./qr";
import { Answered, remoteState } from "./relay";
import type { Words } from "./words";

type Shown =
  | { at: "checking" }
  | { at: "off" }
  | { at: "waiting" }
  | { at: "code"; code: string; ends: number }
  | { at: "number"; first: string; answer: (second: string) => void }
  | { at: "confirm"; by: Listed; yes: () => void }
  | { at: "listing"; by: Listed }
  | { at: "approved" }
  | { at: "removed" }
  | { at: "newList" }
  | { at: "unreachable" }
  | { at: "failed"; reason: string };

/** Which way the person asked to be told of, while nothing is open. */
type View = "numbers" | "qr" | "lost";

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
  nickname,
  onSignOut,
  onSignedOut,
}: {
  words: Words;
  nickname: string;
  onSignOut: () => void;
  onSignedOut: () => void;
}) {
  const [shown, setShown] = useState<Shown>({ at: "checking" });
  const [view, setView] = useState<View>("numbers");
  const [attempt, setAttempt] = useState(0);
  const running = useRef<AbortController>(null);

  useEffect(() => {
    const leaving = new AbortController();
    running.current = leaving;
    const show = (next: Shown) => {
      if (!leaving.signal.aborted) setShown(next);
    };
    const run = async () => {
      const state = await remoteState();
      if (!state) return show({ at: "off" });
      const stands = await standing(state);
      // A removed browser's session stays claimed by the device it was.
      if (stands === "removed") return show({ at: "removed" });
      if (stands === "newList") return show({ at: "newList" });
      if (stands === "new") {
        await join(
          state,
          browserName(navigator.userAgent),
          {
            waiting: () => show({ at: "waiting" }),
            code: (code, ends) => show({ at: "code", code, ends }),
            number: (first) =>
              new Promise((answer) => show({ at: "number", first, answer })),
            confirm: (by) =>
              new Promise((yes) =>
                show({ at: "confirm", by, yes: () => yes() }),
              ),
            listing: (by) => show({ at: "listing", by }),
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
  const cancel = () => {
    running.current?.abort(CANCELLED);
    again();
  };

  // A code that is up is withdrawn as the person turns from it.
  const leaveCode = (next: View) => {
    if (shown.at === "code") cancel();
    setView(next);
  };

  const links = (
    <div className="mt-3 -mb-3.5 flex flex-col text-[14px] text-muted-foreground">
      {view !== "lost" && (
        <>
          <button
            type="button"
            className="min-h-11"
            onClick={() =>
              leaveCode(view === "qr" || shown.at === "code" ? "numbers" : "qr")
            }
          >
            {view === "qr" || shown.at === "code"
              ? words.byNumbers
              : words.byCode}
          </button>
          <button
            type="button"
            className="min-h-11"
            onClick={() => leaveCode("lost")}
          >
            {words.noDevice}
          </button>
        </>
      )}
    </div>
  );
  const keeps = (
    <p className="mt-5 rounded-[10px] bg-muted px-3.5 py-3 text-[14px] whitespace-pre-line text-muted-foreground">
      {words.keeps}
    </p>
  );
  const cancelButton = (
    <Button variant="outline" className={`${BIG} ${OUTLINE}`} onClick={cancel}>
      {words.cancel}
    </Button>
  );

  let card = null;
  if (view === "lost" && shown.at === "waiting") {
    card = (
      <>
        <Title>{words.lostTitle}</Title>
        <Text>{words.lost}</Text>
        <Text>{words.lostHow}</Text>
        <Button
          variant="outline"
          className={`${BIG} ${OUTLINE}`}
          onClick={() => setView("numbers")}
        >
          {words.back}
        </Button>
      </>
    );
  } else if (shown.at === "waiting") {
    card = (
      <>
        <Title>{view === "qr" ? words.scanTitle : words.waitTitle}</Title>
        <Text>{view === "qr" ? words.scan : words.wait}</Text>
        <Waiting>{words.waiting}</Waiting>
        {keeps}
        {links}
      </>
    );
  } else if (shown.at === "code") {
    card = (
      <>
        <Title>{words.scanTitle}</Title>
        <Text>{words.scan}</Text>
        <Qr text={shown.code} label={words.codeLabel} />
        <Left words={words} ends={shown.ends} />
        {keeps}
        {links}
      </>
    );
  } else if (shown.at === "number") {
    card = (
      <>
        <Title>{words.connectTitle}</Title>
        <p className="mt-6.5 text-muted-foreground">{words.typeThere}</p>
        <p className="mt-3 flex justify-center gap-4 text-[42px] leading-none font-title tracking-[0.03em] tabular-nums">
          <span>{shown.first.slice(0, 3)}</span>
          <span>{shown.first.slice(3)}</span>
        </p>
        <hr className="mt-7" />
        <SixCells label={words.typeHere} answer={shown.answer} />
        {cancelButton}
      </>
    );
  } else if (shown.at === "confirm") {
    card = (
      <>
        <Picture of={shown.by} />
        <Title>{words.connectTo(shown.by.name)}</Title>
        <Text>
          {shown.by.kind === "phone" ? words.alsoOnPhone : words.alsoThere}
        </Text>
        <div className="mt-6.5 flex gap-2.5">
          <Button
            variant="outline"
            className={`${BUTTON} ${OUTLINE} flex-1`}
            onClick={cancel}
          >
            {words.cancel}
          </Button>
          <Button className={`${BUTTON} flex-1`} onClick={shown.yes}>
            {words.connect}
          </Button>
        </div>
      </>
    );
  } else if (shown.at === "listing") {
    card = (
      <>
        <Picture of={shown.by} />
        <Title>{words.allowThere}</Title>
        <Waiting>{words.waitingFor(shown.by.name)}</Waiting>
        {cancelButton}
      </>
    );
  } else if (shown.at === "approved") {
    card = <Text>{words.approved}</Text>;
  } else if (shown.at === "removed") {
    card = (
      <div role="alert">
        <Title>{words.removedTitle}</Title>
        <Text>{words.removed}</Text>
        <Button className={BIG} onClick={onSignOut}>
          {words.signOut}
        </Button>
      </div>
    );
  } else if (shown.at === "newList") {
    card = (
      <div role="alert">
        <Title>{words.newListTitle}</Title>
        <Text>{words.newList}</Text>
      </div>
    );
  } else if (shown.at === "unreachable") {
    card = (
      <>
        <p role="alert">{words.unreachable}</p>
        <Button className={BIG} onClick={again}>
          {words.retry}
        </Button>
      </>
    );
  } else if (shown.at === "failed") {
    const [title, text] =
      shown.reason === "number"
        ? [words.wrongTitle, words.wrong]
        : shown.reason === "late"
          ? [words.lateTitle, words.late]
          : shown.reason === "tries"
            ? [words.blockedTitle, words.blocked]
            : shown.reason === "older"
              ? [words.failedTitle, words.olderList]
              : [words.failedTitle, words.failed];
    card = (
      <>
        <div role="alert">
          <Title>{title}</Title>
          <Text>{text}</Text>
        </div>
        {shown.reason === "tries" ? (
          <Cells typed="" off />
        ) : (
          <Button className={BIG} onClick={again}>
            {words.startAgain}
          </Button>
        )}
      </>
    );
  }

  return (
    <>
      {shown.at === "checking" && (
        <p className="mt-6 text-muted-foreground">{words.loading}</p>
      )}
      {card && <Card>{card}</Card>}
      <p className="mt-3.5 flex min-h-11 items-center gap-1 text-[14px] text-muted-foreground">
        <span>{words.account(nickname)}</span>
        {shown.at !== "removed" && (
          <button
            type="button"
            className="min-h-11 px-2 text-foreground underline underline-offset-4"
            onClick={onSignOut}
          >
            {words.signOut}
          </button>
        )}
      </p>
    </>
  );
}

function Title({ children }: { children: string }) {
  return (
    <h1 className="text-[20px] font-title tracking-[-0.015em] sm:text-[21px]">
      {children}
    </h1>
  );
}

function Text({ children }: { children: string }) {
  return (
    <p className="mt-2 whitespace-pre-line text-muted-foreground">{children}</p>
  );
}

function Waiting({ children }: { children: string }) {
  return (
    <p className="mt-5.5 flex items-center justify-center gap-2.25 text-muted-foreground">
      <LoaderCircle aria-hidden className="size-4 animate-spin" />
      {children}
    </p>
  );
}

function Picture({ of }: { of: Listed }) {
  const Icon = of.kind === "phone" ? Smartphone : Laptop;
  return (
    <div className="mx-auto mb-4.5 grid size-15 place-items-center rounded-[17px] bg-muted">
      <Icon aria-hidden className="size-7" />
    </div>
  );
}

/** How long the code has, counted down each second. */
function Left({ words, ends }: { words: Words; ends: number }) {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const each = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(each);
  }, []);
  const seconds = Math.max(0, Math.ceil((ends - now) / 1000));
  return (
    <p className="text-muted-foreground tabular-nums">
      {words.left(Math.floor(seconds / 60), seconds % 60)}
    </p>
  );
}

/** Six places, the first three apart from the last. */
function Cells({ typed, off }: { typed: string; off?: boolean }) {
  return (
    <div
      aria-hidden
      className={`flex justify-center gap-1.75 ${off ? "mt-5.5" : "mt-3"}`}
    >
      {[0, 1, 2, 3, 4, 5].map((at) => (
        <span
          key={at}
          className={[
            "grid h-13.5 w-11 place-items-center rounded-[10px] border text-2xl font-semibold",
            at === 3 ? "ml-2.5" : "",
            off ? "bg-muted opacity-55" : "border-input",
            at === typed.length && !off
              ? "group-focus-within:border-ring group-focus-within:ring-3 group-focus-within:ring-ring/35"
              : "",
          ].join(" ")}
        >
          {typed[at]}
        </span>
      ))}
    </div>
  );
}

/** One field drawn as six cells, answered as the sixth is typed. */
function SixCells({
  label,
  answer,
}: {
  label: string;
  answer: (typed: string) => void;
}) {
  const [typed, setTyped] = useState("");
  return (
    <label className="group relative mt-6.5 block">
      <span className="text-muted-foreground">{label}</span>
      <input
        value={typed}
        inputMode="numeric"
        autoComplete="off"
        autoFocus
        maxLength={6}
        className="absolute inset-0 size-full opacity-0"
        onChange={(event) => {
          setTyped(event.target.value);
          if (event.target.value.length === 6) answer(event.target.value);
        }}
      />
      <Cells typed={typed} />
    </label>
  );
}
