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

import { Toast } from "@garam/design/ui/toast";
import { CircleAlertIcon } from "lucide-react";
import { useTranslator } from "@/lib/messages/locale-context";

/** How long a person may take back an act, the app's too. */
export const UNDO_MS = 10_000;

const LEAVING = "garam:leaving-console";

/**
 * Sends every act still waiting. Called before what ends the session,
 * while a request still carries it.
 */
export function sendWaitingActs() {
  window.dispatchEvent(new Event(LEAVING));
}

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
  /** What the notice says where the act was refused. */
  failed: string;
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
 * An act that waits before it is sent. A page that is left while it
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
  /** Its act was accepted and can still be reversed. */
  sent?: boolean;
  /** Closed while its act was still to be answered; a refusal opens it. */
  closed?: boolean;
};

type Api = {
  /**
   * Sends the act once its notice has been seen for `UNDO_MS`, or is
   * closed, unless the person takes it back first. An act that cannot be sent again (a cancelled
   * invitation, a removed member) is deferred this way rather than
   * undone afterwards, since nothing could put it back as it was.
   * Where the console is left first the act is sent at once, as a
   * request the browser finishes after the page is gone, and the
   * undo is given up.
   */
  defer: (act: Deferred) => void;
  /**
   * Sends the act now and offers `undo`, which sends its reverse, for
   * `UNDO_MS` of the clock: a late reverse would write over what was
   * changed since. An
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

/** How long the word that an act was sent stays. */
const DONE_MS = 3000;

/**
 * Holds the acts waiting to be sent and shows each as a notice with its
 * Undo. The time of one not sent yet runs while its notice is seen. A
 * tab that closes or a console that is left while one waits sends it
 * first, since the person asked for it, with a `keepalive` request that
 * outlives the page, and gives up the undo.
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
  const sends = useRef(new Map<number, () => void>());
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
      patch(id, { phase: "sending" });
      const result = await act
        .commit()
        .catch((): UndoResult => ({ ok: false, message: t("undo.failed") }));
      act.onSettled?.(result);
      if (result.ok) {
        patch(id, { phase: "done", message: act.done });
      } else {
        patch(id, {
          phase: "failed",
          message: act.failed,
          detail: result.message,
          closed: false,
        });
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
      const settle = () => {
        sends.current.delete(id);
        leaving.current.delete(id);
        cancels.current.delete(id);
      };
      sends.current.set(id, () => {
        settle();
        void finish(id, act);
      });
      leaving.current.set(id, () => {
        settle();
        patch(id, null);
        void fetch(`/api/v1${act.leaveWith.path}`, {
          method: "DELETE",
          keepalive: true,
          credentials: "same-origin",
        }).catch(() => undefined);
      });
      cancels.current.set(id, () => {
        settle();
        act.onUndo?.();
        patch(id, null);
      });
    },
    [finish, patch],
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
            patch(id, {
              phase: "failed",
              message: act.failed,
              detail: result.message,
              closed: false,
            });
            return;
          }
          patch(id, { phase: "waiting", sent: true, message: act.done });
          const until = Date.now() + delay;
          const lapse = setTimeout(() => {
            cancels.current.delete(id);
            patch(id, null);
          }, delay);
          cancels.current.set(id, () => {
            clearTimeout(lapse);
            // A timer held back by a sleeping machine is not waited for.
            if (Date.now() >= until) {
              patch(id, null);
              return;
            }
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
                  patch(id, {
                    phase: "failed",
                    message: t("undo.notUndone"),
                    detail: back.message,
                    closed: false,
                  });
                }
              });
          });
        });
    },
    [delay, patch, t],
  );

  useEffect(() => {
    const waiting = leaving.current;
    const flush = () => {
      for (const leave of [...waiting.values()]) leave();
    };
    window.addEventListener("pagehide", flush);
    window.addEventListener(LEAVING, flush);
    return () => {
      window.removeEventListener("pagehide", flush);
      window.removeEventListener(LEAVING, flush);
      flush();
    };
  }, []);

  const undo = (id: number) => {
    const cancel = cancels.current.get(id);
    cancels.current.delete(id);
    cancel?.();
  };

  // One not sent yet is sent: its time is up, or the person put it
  // away. One being sent is only put out of sight, so that a refusal
  // can open it. Any other is gone, and with it the way to take the act
  // back.
  const close = (entry: Entry) => {
    const send = sends.current.get(entry.id);
    if (send) {
      send();
      return;
    }
    if (entry.phase === "sending") {
      patch(entry.id, { closed: true });
      return;
    }
    cancels.current.delete(entry.id);
    patch(entry.id, null);
  };

  const api = useMemo<Api>(() => ({ defer, sendNow }), [defer, sendNow]);

  return (
    <Context.Provider value={api}>
      {children}
      {entries
        .filter((entry) => !entry.closed)
        .map((entry) => (
          <Toast
            // A new phase is a new notice, with its own time to stay.
            key={`${entry.id} ${entry.phase}`}
            alert={entry.phase === "failed"}
            icon={
              entry.phase === "failed" ? (
                <CircleAlertIcon aria-hidden />
              ) : undefined
            }
            // An undo not yet taken is not pushed out by newer notices.
            first={entry.phase === "waiting"}
            title={entry.message}
            action={
              entry.phase === "waiting"
                ? { label: t("undo.action"), run: () => undo(entry.id) }
                : undefined
            }
            // A failure stays until it is closed, and the reverse of
            // a sent act is timed by the clock, not by being seen.
            duration={
              entry.phase === "done"
                ? DONE_MS
                : entry.phase === "waiting" && !entry.sent
                  ? delay
                  : undefined
            }
            close={() => close(entry)}
          >
            {entry.phase === "failed" && entry.detail ? (
              // Under `children` and not `text`, which is cut at two
              // lines: what to do comes at the end of the sentence.
              <span className="mt-px block text-xs break-words text-muted-foreground">
                {entry.detail}
              </span>
            ) : null}
          </Toast>
        ))}
    </Context.Provider>
  );
}
