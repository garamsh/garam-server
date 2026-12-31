"use client";

import { usePathname, useRouter } from "next/navigation";
import { useState, useTransition } from "react";

import { Banner } from "@garam/design/components/banner";
import { Button } from "@garam/design/ui/button";
import { giveBotParts } from "@/features/orgs/actions";
import { useTranslator } from "@/lib/messages/locale-context";

/**
 * What a bot just made was to be given and was not, as the page it was
 * made on names it in the address. Trying again gives those alone.
 */
export function BotPartsMissing({
  org,
  bot,
  connections,
  team,
}: {
  org: string;
  bot: string;
  connections: string[];
  team?: { value: string; name: string };
}) {
  const t = useTranslator();
  const router = useRouter();
  const path = usePathname();
  const [left, setLeft] = useState({ connections, team: team?.value });
  const [pending, start] = useTransition();
  const names = [...left.connections, ...(left.team ? [team!.name] : [])];
  if (names.length === 0) return null;

  const retry = () =>
    start(async () => {
      const parts = new FormData();
      parts.set("org", org);
      parts.set("bot", bot);
      for (const one of left.connections) parts.append("connection", one);
      if (left.team) parts.set("team", left.team);
      let missing;
      try {
        missing = await giveBotParts(parts);
      } catch (error) {
        console.error(error);
        return;
      }
      setLeft({ connections: missing.connections, team: missing.team });
      // A reload must not say again what has been given.
      if (missing.connections.length === 0 && !missing.team) {
        router.replace(path);
      }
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
