import Link from "next/link";

import { StatusDot } from "@/components/status-dot";
import { Time } from "@/components/time";
import type { Agent } from "@/features/orgs";
import { BOT_STATUS } from "@garam/design/lib/bot-status";
import { cn } from "@garam/design/lib/utils";
import { Button } from "@garam/design/ui/button";

import {
  isFailingHealth,
  reportedDots,
  reportedState,
  type Holder,
  type ReportedState,
} from "../../../../../_components/agent-status";

/** What each state says of the bot, in what garam saw of it. */
const SENTENCE: Record<ReportedState, (name: string) => string> = {
  working: (name) => `${name} is reporting normally.`,
  starting: (name) => `${name} is still starting.`,
  notResponding: (name) => `garam has lost the connection to ${name}.`,
  setupFailed: (name) => `Setting ${name} up failed.`,
};

/**
 * The bot's one state and a sentence for it, with the two reports it is
 * derived from folded under "Status details" (ADR-0053), open where the
 * state needs attention.
 */
export function BotStatusCard({
  name,
  agent,
  holder,
  placeHref,
}: {
  name: string;
  agent: Agent;
  holder: Holder | null;
  /** The page of the place it runs on, where that place has one. */
  placeHref: string | undefined;
}) {
  const state = reportedState(agent);
  const status = BOT_STATUS[state];
  const failing = isFailingHealth(status);
  const { setup, connection } = reportedDots(agent);
  return (
    <section
      aria-label="Status"
      className={cn(
        "flex flex-col gap-3 rounded-xl border bg-card p-4",
        failing && "border-destructive/40",
      )}
    >
      <div className="flex flex-col gap-1">
        <StatusDot {...status} />
        <p>
          {SENTENCE[state](name)}{" "}
          {holder === null ? (
            "Nothing runs it now."
          ) : (
            <>
              {state === "notResponding"
                ? "It was running on "
                : "Its place is "}
              <strong className="font-semibold">{holder.name}</strong>.
            </>
          )}
        </p>
      </div>
      {placeHref && holder && (
        <Button asChild variant="outline" size="sm" className="self-start">
          <Link href={placeHref}>Open {holder.name}</Link>
        </Button>
      )}
      <details open={failing} className="border-t pt-3">
        <summary className="cursor-pointer rounded-sm text-muted-foreground outline-none focus-visible:ring-3 focus-visible:ring-ring/50">
          Status details
        </summary>
        <dl className="grid gap-x-6 gap-y-1.5 pt-2 sm:grid-cols-[10rem_1fr]">
          <dt className="text-muted-foreground">Setup on its place</dt>
          <dd>
            <StatusDot {...setup} />
          </dd>
          <dt className="text-muted-foreground">Connection</dt>
          <dd className="flex flex-wrap items-center gap-x-2">
            <StatusDot {...connection} />
            <span className="text-muted-foreground">
              last report <Time value={agent.updatedAt} />
            </span>
          </dd>
        </dl>
      </details>
    </section>
  );
}
