import { Time } from "@/components/time";
import type { AgentEvent } from "@/features/orgs";

import { Section } from "../../../../../_components/section";

const WORDS: Record<AgentEvent["kind"], Record<string, string>> = {
  provisioning: {
    pending: "Setup is waiting for a place",
    provisioned: "Setup started",
    ready: "Setup finished",
    failed: "Setup failed",
  },
  runtime: {
    unknown: "The bot has not reported",
    connected: "The bot connected",
    disconnected: "The bot stopped responding",
  },
};

/** What one change of state says, in the words of the status card. */
export function eventSentence(event: AgentEvent): string {
  return WORDS[event.kind][event.state] ?? `Now ${event.state}`;
}

/**
 * The bot's recent changes of state, newest first (#2206). `events` is
 * null where the read was refused, which the card says rather than
 * showing an empty list as though nothing had happened.
 */
export function BotEventsCard({ events }: { events: AgentEvent[] | null }) {
  return (
    <Section region className="rounded-xl border bg-card p-4" title="Events">
      {events === null ? (
        <p className="text-muted-foreground">Events are not shown to you.</p>
      ) : events.length === 0 ? (
        <p className="text-muted-foreground">Nothing has changed yet.</p>
      ) : (
        <ol className="flex flex-col gap-2">
          {events.map((event) => (
            <li
              key={`${event.at}-${event.kind}-${event.state}`}
              className="flex flex-wrap items-baseline gap-x-3"
            >
              <Time value={event.at} className="text-muted-foreground" />
              <span>{eventSentence(event)}</span>
            </li>
          ))}
        </ol>
      )}
    </Section>
  );
}
