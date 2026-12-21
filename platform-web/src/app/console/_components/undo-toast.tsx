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
  /**
   * Called once the act is as it was: at once where it waited, and
   * after the reverse was sent and accepted where it was sent first. A
   * reverse the server refused leaves the act standing and calls
   * nothing.
   */
  onUndo?: () => void;
  /** Called once the act was sent and answered, whichever the answer. */
  onSettled?: (result: UndoResult) => void;
};

/**
 * An act that waits before it is sent. A page that closes while it
 * waits cannot count on a Server Action finishing, so the act also says
 * the request the browser may send as the page goes: `path` is the
 * platform route that does the same as `commit`, called with DELETE.
 */
export type Deferred = Undoable & { leaveWith: { path: string } };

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
   * Where the page closes first the act is sent at once, as a
   * request the browser finishes after the page is gone, and the
   * undo is given up.
   */
  defer: (act: Deferred) => void;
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
 * sends it first, since the person asked for it, with a `keepalive`
 * request that outlives the page, and gives up the undo; Escape is left
 * to the dialogs.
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
  const leaving = useRef(new Map<number, () => void>());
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
      leaving.current.delete(id);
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
    (act: Deferred) => {
      const id = (next.current += 1);
      setEntries((all) => [
        ...all,
        { id, message: act.message, phase: "waiting" },
      ]);
      const send = () => {
        const timer = timers.current.get(id);
        if (timer !== undefined) clearTimeout(timer);
        cancels.current.delete(id);
        void finish(id, act);
      };
      leaving.current.set(id, () => {
        const timer = timers.current.get(id);
        if (timer !== undefined) clearTimeout(timer);
        timers.current.delete(id);
        leaving.current.delete(id);
        cancels.current.delete(id);
        patch(id, null);
        void fetch(`/api/v1${act.leaveWith.path}`, {
          method: "DELETE",
          keepalive: true,
          credentials: "same-origin",
        }).catch(() => undefined);
      });
      timers.current.set(id, setTimeout(send, delay));
      cancels.current.set(id, () => {
        const timer = timers.current.get(id);
        if (timer !== undefined) clearTimeout(timer);
        timers.current.delete(id);
        leaving.current.delete(id);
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
                if (back.ok) {
                  act.onUndo?.();
                  patch(id, null);
                } else {
                  patch(id, { phase: "failed", detail: back.message });
                }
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
      for (const leave of [...leaving.current.values()]) leave();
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
