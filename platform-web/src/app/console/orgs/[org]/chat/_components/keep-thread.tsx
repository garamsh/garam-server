"use client";

import { createContext, use, useEffect, useMemo, useState } from "react";

import { useTranslator } from "@/lib/messages/locale-context";

/** How much of a conversation's page the server could read. */
export type Drawn = "whole" | "partial" | "failed";

/** How long the server may be out of reach before it is said. */
export const LOST_MS = 30_000;

const Connection = createContext<{
  /** Whether the last redraw failed, so another is owed. */
  owed: boolean;
  /** Whether the server has been out of reach for `LOST_MS`. */
  lost: boolean;
  /** Tells that a question or a redraw is out unanswered, or is not. */
  report: (unheard: boolean) => void;
}>({ owed: false, lost: false, report: () => {} });

export function useConnection() {
  return use(Connection);
}

/**
 * Keeps an open conversation on show, and with it what is being written,
 * where the server was down as the page was drawn again. A redraw that
 * read the messages and missed something beside them, as the bot's
 * state, is shown only for a newer message. Another page of the
 * conversation is not the one on show, so failing to read it is said.
 * With nothing to keep, what the server drew is shown. It is keyed by
 * the conversation, so none is kept for another.
 */
export function KeepThread({
  drawn,
  view,
  latest,
  children,
}: {
  drawn: Drawn;
  /** The page of the conversation asked for, empty for the latest. */
  view: string;
  /** The newest message drawn, empty for none. */
  latest: string;
  children: React.ReactNode;
}) {
  const [held, setHeld] = useState<{
    drawn: Drawn;
    view: string;
    latest: string;
    children: React.ReactNode;
  } | null>(null);
  const [unheard, report] = useState(false);
  const [lost, setLost] = useState(false);
  const failed = drawn === "failed";
  const keep =
    held !== null &&
    held.view === view &&
    (failed ||
      (drawn === "partial" &&
        held.drawn === "whole" &&
        held.latest === latest));
  if (!keep && !failed && held?.children !== children) {
    setHeld({ drawn, view, latest, children });
  }

  const out = failed || unheard;
  useEffect(() => {
    if (!out) return;
    const timer = window.setTimeout(() => setLost(true), LOST_MS);
    return () => {
      window.clearTimeout(timer);
      setLost(false);
    };
  }, [out]);

  const connection = useMemo(
    () => ({ owed: failed, lost, report }),
    [failed, lost],
  );
  return (
    <Connection value={connection}>
      {keep ? held.children : children}
    </Connection>
  );
}

/** Says in one line that the server has been out of reach for a while. */
export function ConnectionLost() {
  const t = useTranslator();
  const { lost } = useConnection();
  return (
    <p role="status" className="text-xs text-muted-foreground not-empty:pb-2">
      {lost && t("chat.lost")}
    </p>
  );
}
