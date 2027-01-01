"use client";

import { runBots, type RunBotsState } from "@/features/orgs/actions";
import { useTranslator } from "@/lib/messages/locale-context";

import { ActionDialog } from "./action-dialog";
import { whom } from "./whom";

/** The bots a person stops or starts again, and which of the two. */
export type Run = {
  act: "stop" | "start";
  bots: { id: string; name: string }[];
  /** Bots chosen with them that this cannot be asked of, and why. */
  left?: { id: string; name: string; reason: string }[];
};

/**
 * Stops a cluster's bots, or starts them again, after saying what
 * follows from it. Where garam refuses some, the dialog stays with each
 * by name and the reason, and asking again is for those alone.
 */
export function RunBotsDialog({
  org,
  run,
  onChange,
  returnFocus,
}: {
  org: string;
  /** What is asked; null while the dialog is closed. */
  run: Run | null;
  onChange: (run: Run | null) => void;
  returnFocus?: React.RefObject<HTMLElement | null>;
}) {
  const t = useTranslator();
  const { act, bots, left = [] } = run ?? { act: "stop", bots: [] };
  const who = whom(bots, t);
  return (
    <ActionDialog<RunBotsState>
      open={run !== null}
      onOpenChange={(open) => !open && onChange(null)}
      returnFocus={returnFocus}
      title={t(`agentPage.run.${act}Title`, { who })}
      description={<p>{t(`agentPage.run.${act}Body`)}</p>}
      action={runBots}
      initialState={{ status: "idle" }}
      fields={{ org, act }}
      confirmLabel={t(`agentPage.run.${act}`)}
      pendingLabel={t(`agentPage.run.${act}Pending`)}
      done={(state) => state.status === "done" && state.refused.length === 0}
      onAnswer={(state) => {
        if (state.status !== "done" || state.refused.length === 0) return;
        const refused = new Set(state.refused.map((entry) => entry.bot));
        onChange({ act, bots: bots.filter((bot) => refused.has(bot.id)) });
      }}
      outcome={(state) =>
        state.status === "done" ? t(`agentPage.run.${act}Asked`, { who }) : null
      }
    >
      {(state) => (
        <>
          {bots.map((bot) => (
            <input key={bot.id} type="hidden" name="bot" value={bot.id} />
          ))}
          {left.length > 0 && (
            <ul className="flex flex-col gap-1 text-muted-foreground">
              {left.map((bot) => (
                <li key={bot.id}>
                  {bot.name}: {bot.reason}
                </li>
              ))}
            </ul>
          )}
          {state.status === "done" && state.refused.length > 0 && (
            <ul role="alert" className="flex flex-col gap-1 text-danger">
              {state.refused.map((entry) => (
                <li key={entry.bot}>
                  {bots.find((bot) => bot.id === entry.bot)?.name ?? entry.bot}:{" "}
                  {entry.message}
                </li>
              ))}
            </ul>
          )}
        </>
      )}
    </ActionDialog>
  );
}
