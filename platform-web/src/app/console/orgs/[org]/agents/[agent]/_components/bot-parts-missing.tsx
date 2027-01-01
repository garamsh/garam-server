"use client";

import { useState, useSyncExternalStore, useTransition } from "react";

import { Banner } from "@garam/design/components/banner";
import { Button } from "@garam/design/ui/button";
import { giveBotParts } from "@/features/orgs/actions";
import { useTranslator } from "@/lib/messages/locale-context";

import {
  keepParts,
  parseParts,
  storedParts,
  subscribeKeptParts,
} from "../../../../../_components/bot-parts-kept";

/**
 * What a bot just made was to be given and was not, as this tab kept it
 * when it made the bot. Trying again gives those alone.
 */
export function BotPartsMissing({ org, bot }: { org: string; bot: string }) {
  const t = useTranslator();
  const stored = useSyncExternalStore(
    subscribeKeptParts,
    () => storedParts(org, bot),
    () => null,
  );
  // What a retry left, shown even where it could not be written back.
  const [retried, setRetried] = useState<ReturnType<typeof parseParts>>(null);
  const [pending, start] = useTransition();
  const left = retried ?? parseParts(stored);
  if (!left) return null;
  const names = [...left.connections, ...(left.team ? [left.team.name] : [])];
  if (names.length === 0) return null;

  const retry = () =>
    start(async () => {
      const parts = new FormData();
      parts.set("org", org);
      parts.set("bot", bot);
      for (const one of left.connections) parts.append("connection", one);
      if (left.team) parts.set("team", left.team.value);
      let missing;
      try {
        missing = await giveBotParts(parts);
      } catch (error) {
        console.error(error);
        return;
      }
      const rest = {
        connections: missing.connections,
        team: missing.team ? left.team : undefined,
      };
      setRetried(rest);
      keepParts(org, bot, rest);
    });

  return (
    <Banner
      tone="warn"
      title={t("addMember.partsMissing", { names: names.join(", ") })}
      action={
        <Button
          type="button"
          variant="outline"
          disabled={pending}
          onClick={retry}
        >
          {t("addMember.partsRetry")}
        </Button>
      }
    />
  );
}
