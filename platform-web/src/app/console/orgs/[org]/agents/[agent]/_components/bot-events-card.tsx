import { Time } from "@/components/time";
import type { AgentEvent } from "@/features/orgs";
import type { MessageKey, Translate } from "@/lib/messages";

import { Section } from "../../../../../_components/section";

const WORDS: Record<AgentEvent["kind"], Record<string, MessageKey>> = {
  provisioning: {
    pending: "agentPage.events.provisioning.pending",
    provisioned: "agentPage.events.provisioning.provisioned",
    ready: "agentPage.events.provisioning.ready",
    failed: "agentPage.events.provisioning.failed",
  },
  runtime: {
    unknown: "agentPage.events.runtime.unknown",
    connected: "agentPage.events.runtime.connected",
    disconnected: "agentPage.events.runtime.disconnected",
  },
};

/** What one change of state says, in the words of the status card. */
export function eventSentence(event: AgentEvent, t: Translate): string {
  const key = WORDS[event.kind][event.state];
  return key === undefined
    ? t("agentPage.events.now", { state: event.state })
    : t(key);
}

/**
 * The bot's recent changes of state, newest first (#2206). `events` is
 * null where the read was refused, which the card says rather than
 * showing an empty list as though nothing had happened.
 */
export function BotEventsCard({
  events,
  t,
}: {
  events: AgentEvent[] | null;
  t: Translate;
}) {
  return (
    <Section
      region
      className="rounded-xl border bg-card p-4"
      title={t("agentPage.events.title")}
    >
      {events === null ? (
        <p className="text-muted-foreground">{t("agentPage.events.refused")}</p>
      ) : events.length === 0 ? (
        <p className="text-muted-foreground">{t("agentPage.events.none")}</p>
      ) : (
        <ol className="flex flex-col gap-2">
          {events.map((event) => (
            <li
              key={`${event.at}-${event.kind}-${event.state}`}
              className="flex flex-wrap items-baseline gap-x-3"
            >
              <Time value={event.at} className="text-muted-foreground" />
              <span>{eventSentence(event, t)}</span>
            </li>
          ))}
        </ol>
      )}
    </Section>
  );
}
