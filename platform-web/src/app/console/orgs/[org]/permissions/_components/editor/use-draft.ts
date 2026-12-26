"use client";

import { useCallback, useEffect, useRef, useState } from "react";

import {
  newPicking,
  type CheckOutcome,
  type Choices,
  type Picking,
  type PolicyDraft,
  type Problem,
} from "./model";

/** How long typing rests before the text is checked. */
export const CHECK_AFTER_MS = 400;
/** How long a check refused or not made waits before it is asked again. */
export const RETRY_AFTER_MS = 5000;

/** What the latest answered check said of the text. */
export interface Report {
  problems: readonly Problem[];
  choices?: Choices;
  /** The text the problems' places are in. */
  text: string;
}

interface State {
  text: string;
  /** Absent until a check of this draft is answered. */
  report: Report | null;
  /** Choices not yet written into the text. */
  picking: Picking | null;
  /** What the service refused of the choices being edited. */
  refused: readonly Problem[];
  /** A check could not be made, or was refused for now. */
  unchecked: boolean;
}

/**
 * The text of a policy and what the service says of it. The text is
 * the policy: an edit of the choices changes it only through a check
 * that writes them, and until then nothing is saved.
 */
export function useDraft({
  initialText,
  org,
  kind,
  check,
}: {
  initialText: string;
  org: string;
  kind: string;
  check: (kind: string, draft: PolicyDraft) => Promise<CheckOutcome>;
}) {
  const [state, setState] = useState<State>(() => ({
    text: initialText,
    report: null,
    picking: initialText === "" ? newPicking(org) : null,
    refused: [],
    unchecked: false,
  }));
  // Only the answer of the latest question is taken.
  const asked = useRef(0);
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined);
  const latest = useRef(state);
  const checkRef = useRef(check);
  useEffect(() => {
    checkRef.current = check;
  }, [check]);

  const put = useCallback((change: Partial<State>) => {
    latest.current = { ...latest.current, ...change };
    setState(latest.current);
  }, []);

  const ask = useCallback(
    (wait: number, format = false) => {
      clearTimeout(timer.current);
      const turn = ++asked.current;
      timer.current = setTimeout(async function run() {
        const { picking, text } = latest.current;
        if (picking ? picking.emptied.size > 0 : text.trim() === "") return;
        const answer = await checkRef
          .current(kind, picking ? { choices: picking.choices } : { text })
          .catch((): CheckOutcome => ({ status: "failed" }));
        if (turn !== asked.current) return;
        if (answer.status !== "ok") {
          put({ unchecked: true });
          timer.current = setTimeout(run, RETRY_AFTER_MS);
          return;
        }
        if (picking) {
          if (answer.problems.length > 0 || answer.text === undefined) {
            put({ refused: answer.problems, unchecked: false });
            return;
          }
          put({
            text: answer.text,
            picking: null,
            refused: [],
            unchecked: false,
            report: {
              problems: [],
              choices: answer.choices,
              text: answer.text,
            },
          });
          return;
        }
        const next = format && answer.text !== undefined ? answer.text : text;
        put({
          text: next,
          unchecked: false,
          report: {
            problems: answer.problems,
            choices: answer.choices,
            text: next,
          },
        });
      }, wait);
    },
    [kind, put],
  );

  // The starting text, and the same draft read as another kind.
  useEffect(() => {
    put({ report: null, refused: [] });
    ask(0);
    return () => {
      asked.current += 1;
      clearTimeout(timer.current);
    };
  }, [ask, put]);

  const type = useCallback(
    (text: string) => {
      if (text === latest.current.text) return;
      put({ text, picking: null, refused: [] });
      ask(CHECK_AFTER_MS);
    },
    [ask, put],
  );
  const pick = useCallback(
    (picking: Picking) => {
      put({ picking, refused: [] });
      ask(CHECK_AFTER_MS);
    },
    [ask, put],
  );
  const format = useCallback(() => ask(0, true), [ask]);

  const { text, report, picking } = state;
  return {
    ...state,
    type,
    pick,
    format,
    /** The choices on screen: those being edited, or the text's. */
    shown:
      picking ??
      (report?.choices && report.text === text
        ? { choices: report.choices, emptied: new Set<never>() }
        : null),
    /**
     * Whether the text is what the screen says. A failed check of typed
     * text does not hold a save: the save decides (ADR-0438).
     */
    savable: picking === null && text.trim() !== "",
  };
}
