"use client";

import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from "react";

import { Button } from "@garam/design/ui/button";
import { useTranslator } from "@/lib/messages/locale-context";

/** How long a person may take back an act before it is sent. */
export const UNDO_MS = 8000;

/** What an act answers: done, or the sentence that says why not. */
export type UndoResult = { ok: true } | { ok: false; message: string };

/**
 * One act a person may take back. `commit` is what the act does and
 * `message` what the toast says while it can still be taken back;
 * `done` says what followed once it was sent.
 */
export type Undoable = {
  message: string;
  done: string;
  commit: () => Promise<UndoResult>;
  /** Called when the person takes it back, so a hidden row comes back. */
  onUndo?: () => void;
  /** Called once the act was sent and answered, whichever the answer. */
  onSettled?: (result: UndoResult) => void;
};

type Entry = {
  id: number;
  message: string;
  phase: "waiting" | "sending" | "failed" | "done";
  detail?: string;
};

type Api = {
  /**
   * Waits `UNDO_MS`, then sends the act, unless the person takes it
   * back first. An act that cannot be sent again (a cancelled
   * invitation, a removed member) is deferred this way rather than
   * undone afterwards, since nothing could put it back as it was.
   */
  defer: (act: Undoable) => void;
  /**
   * Sends the act now and offers `undo`, which sends its reverse. An
   * act that can be reversed exactly (a role) is sent this way.
   */
  sendNow: (act: Undoable & { undo: () => Promise<UndoResult> }) => void;
};

const Context = createContext<Api | null>(null);

/** The console's undo toasts: the one place that sends a deferred act. */
export function useUndo(): Api {
  const api = useContext(Context);
  if (api === null) throw new Error("useUndo needs an UndoToasts provider");
  return api;
}

/**
 * Holds the acts waiting to be sent and shows each as a line at the
 * bottom of the page with its Undo. A tab that closes while one waits
 * sends it first, since the person asked for it; Escape is left to the
 * dialogs.
 */
export function UndoToasts({
  children,
  delay = UNDO_MS,
}: {
  children: ReactNode;
  /** How long an act waits; the page's own is `UNDO_MS`. */
  delay?: number;
}) {
  const t = useTranslator();
  const [entries, setEntries] = useState<Entry[]>([]);
  const next = useRef(0);
  const timers = useRef(new Map<number, ReturnType<typeof setTimeout>>());
  const pending = useRef(new Map<number, () => void>());
  const cancels = useRef(new Map<number, () => void>());

  const patch = useCallback((id: number, change: Partial<Entry> | null) => {
    setEntries((all) =>
      change === null
        ? all.filter((entry) => entry.id !== id)
        : all.map((entry) =>
            entry.id === id ? { ...entry, ...change } : entry,
          ),
    );
  }, []);

  const finish = useCallback(
    async (id: number, act: Undoable) => {
      pending.current.delete(id);
      timers.current.delete(id);
      patch(id, { phase: "sending" });
      const result = await act
        .commit()
        .catch((): UndoResult => ({ ok: false, message: t("undo.failed") }));
      act.onSettled?.(result);
      if (result.ok) {
        patch(id, { phase: "done", message: act.done });
        setTimeout(() => patch(id, null), 3000);
      } else {
        patch(id, { phase: "failed", detail: result.message });
      }
    },
    [patch, t],
  );

  const defer = useCallback(
    (act: Undoable) => {
      const id = (next.current += 1);
      setEntries((all) => [
        ...all,
        { id, message: act.message, phase: "waiting" },
      ]);
      const send = () => {
        const timer = timers.current.get(id);
        if (timer !== undefined) clearTimeout(timer);
        void finish(id, act);
      };
      pending.current.set(id, send);
      timers.current.set(id, setTimeout(send, delay));
      cancels.current.set(id, () => {
        const timer = timers.current.get(id);
        if (timer !== undefined) clearTimeout(timer);
        timers.current.delete(id);
        pending.current.delete(id);
        act.onUndo?.();
        patch(id, null);
      });
    },
    [delay, finish, patch],
  );
  const sendNow = useCallback(
    (act: Undoable & { undo: () => Promise<UndoResult> }) => {
      const id = (next.current += 1);
      setEntries((all) => [
        ...all,
        { id, message: act.message, phase: "sending" },
      ]);
      void act
        .commit()
        .catch((): UndoResult => ({ ok: false, message: t("undo.failed") }))
        .then((result) => {
          act.onSettled?.(result);
          if (!result.ok) {
            patch(id, { phase: "failed", detail: result.message });
            return;
          }
          patch(id, { phase: "waiting", message: act.done });
          cancels.current.set(id, () => {
            patch(id, { phase: "sending" });
            void act
              .undo()
              .catch((): UndoResult => ({
                ok: false,
                message: t("undo.failed"),
              }))
              .then((back) => {
                act.onSettled?.(back);
                if (back.ok) patch(id, null);
                else patch(id, { phase: "failed", detail: back.message });
              });
          });
          timers.current.set(
            id,
            setTimeout(() => {
              cancels.current.delete(id);
              patch(id, null);
            }, delay),
          );
        });
    },
    [delay, patch, t],
  );

  useEffect(() => {
    const flush = () => {
      for (const send of [...pending.current.values()]) send();
    };
    window.addEventListener("pagehide", flush);
    return () => window.removeEventListener("pagehide", flush);
  }, []);

  const undo = (id: number) => {
    const cancel = cancels.current.get(id);
    const timer = timers.current.get(id);
    if (timer !== undefined) clearTimeout(timer);
    timers.current.delete(id);
    cancels.current.delete(id);
    cancel?.();
  };

  const api = useMemo<Api>(() => ({ defer, sendNow }), [defer, sendNow]);

  return (
    <Context.Provider value={api}>
      {children}
      <div
        role="region"
        aria-label={t("undo.region")}
        className="pointer-events-none fixed bottom-4 left-4 z-50 flex max-w-[calc(100vw-2rem)] flex-col gap-2"
      >
        {entries.map((entry) => (
          <div
            key={entry.id}
            role={entry.phase === "failed" ? "alert" : "status"}
            className="pointer-events-auto flex items-center gap-3 rounded-lg border bg-popover px-3 py-2 text-sm text-popover-foreground shadow-md"
          >
            <span className="min-w-0 wrap-anywhere">
              {entry.message}
              {entry.phase === "failed" && entry.detail
                ? ` ${entry.detail}`
                : ""}
            </span>
            {entry.phase === "waiting" && (
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() => undo(entry.id)}
              >
                {t("undo.action")}
              </Button>
            )}
            {entry.phase === "failed" && (
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() => patch(entry.id, null)}
              >
                {t("undo.dismiss")}
              </Button>
            )}
          </div>
        ))}
      </div>
    </Context.Provider>
  );
}
