import Link from "next/link";

import { StatusDot } from "@/components/status-dot";
import { Time } from "@/components/time";
import { botStatus } from "@/lib/bot-status-words";
import { formatDuration } from "@/lib/format-time";
import { withSlot } from "@/lib/messages/slot";
import type { Agent, lookupStatuses } from "@/features/orgs";
import type { Translate } from "@/lib/messages";
import { cn } from "@garam/design/lib/class-names";
import { Button } from "@garam/design/ui/button";

import {
  botSentence,
  isFailingHealth,
  reportedDots,
  reportedSince,
  reportedState,
  type Holder,
} from "../../../../../_components/agent-status";
import { shownState } from "../../../../../_components/bot-states";

/** Where the sentence has its time: split there, the element goes between. */
const TIME_SLOT = "\u0000";

/** The span the state has held, its sentence from the catalogue around the time. */
function SinceLine({
  since,
  lasted,
  t,
}: {
  since: string;
  lasted: string | null;
  t: Translate;
}) {
  const [before, after] = (
    lasted
      ? t("console.botStatus.sinceFor", { time: TIME_SLOT, duration: lasted })
      : t("console.botStatus.since", { time: TIME_SLOT })
  ).split(TIME_SLOT);
  return (
    <>
      {before}
      <Time value={since} />
      {after}
    </>
  );
}

/**
 * The bot's one state and a sentence for it, with the two reports it is
 * derived from folded under "Status details" (ADR-0053), open where the
 * state needs attention.
 */
export function BotStatusCard({
  agent,
  holder,
  placeHref,
  presence,
  t,
}: {
  agent: Agent;
  presence: Awaited<ReturnType<typeof lookupStatuses>>;
  holder: Holder | null;
  /** The page of the place it runs on, where that place has one. */
  placeHref: string | undefined;
  t: Translate;
}) {
  const state = reportedState(agent);
  const status = botStatus(state, t);
  const failing = isFailingHealth(status);
  const { setup, connection } = reportedDots(agent, t);
  const since = reportedSince(agent);
  const lasted = formatDuration(since);
  return (
    <section
      aria-label={t("agentPage.status.label")}
      className={cn(
        "flex flex-col gap-3 rounded-xl border bg-card p-4",
        failing && "border-destructive/40",
      )}
    >
      <div className="flex flex-col gap-1">
        <StatusDot {...shownState(status, presence, agent.grn, t)} />
        <p>{botSentence(state, holder?.name ?? null, t)}</p>
        <p className="text-muted-foreground">
          <SinceLine since={since} lasted={lasted} t={t} />
        </p>
      </div>
      {placeHref && holder && (
        <Button asChild variant="outline" size="sm" className="self-start">
          <Link href={placeHref}>
            {t("agentPage.status.open", { name: holder.name })}
          </Link>
        </Button>
      )}
      <details open={failing} className="border-t pt-3">
        <summary className="cursor-pointer rounded-sm text-muted-foreground outline-none focus-visible:ring-3 focus-visible:ring-ring/50">
          {t("agentPage.status.details")}
        </summary>
        <dl className="grid gap-x-6 gap-y-1.5 pt-2 sm:grid-cols-[10rem_1fr]">
          <dt className="text-muted-foreground">
            {t("agentPage.status.setup")}
          </dt>
          <dd className="flex flex-wrap items-center gap-x-2">
            <StatusDot {...setup} />
            {agent.provisioningState === "ready" && (
              <span className="text-muted-foreground">
                {withSlot(
                  t("agentPage.status.finished", { when: "{when}" }),
                  "when",
                  <Time value={agent.provisioningSince} />,
                )}
              </span>
            )}
          </dd>
          <dt className="text-muted-foreground">
            {t("agentPage.status.connection")}
          </dt>
          <dd className="flex flex-wrap items-center gap-x-2">
            <StatusDot {...connection} />
            <span className="text-muted-foreground">
              {withSlot(
                t("agentPage.status.lastReport", { when: "{when}" }),
                "when",
                <Time value={agent.updatedAt} />,
              )}
            </span>
          </dd>
        </dl>
      </details>
    </section>
  );
}
