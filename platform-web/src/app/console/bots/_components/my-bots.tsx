"use client";

import { BotLookAvatar } from "@/components/bot-look-avatar";
import { StatusDot, type StatusTone } from "@/components/status-dot";
import type { PersonalBot } from "@/features/orgs";
import { useTranslator } from "@/lib/messages/locale-context";
import { PlaceTag } from "@garam/design/bots/profile.tsx";
import { BotsTable } from "@garam/design/bots/table.tsx";

import { BotWords } from "../../_components/bot-words";
import { EmptyState } from "../../_components/empty-state";
import { PageHeader } from "../../_components/page-header";
import { useMyBots } from "./use-my-bots";

const STATES = {
  working: { tone: "ok", word: "shell.mybots.working" },
  online: { tone: "ok", word: "shell.mybots.online" },
  away: { tone: "warn", word: "people.presence.away" },
  offline: { tone: "neutral", word: "people.presence.offline" },
} as const satisfies Record<string, { tone: StatusTone; word: string }>;

/**
 * The person's own bots, in the table the desktop lists bots in: how
 * each is, as the PC that runs it last said, and which PC that is. The
 * count and the empty screen follow the list as it is read again.
 */
export function MyBots({ bots: first }: { bots: PersonalBot[] }) {
  const t = useTranslator();
  const bots = useMyBots(first);
  const rows = bots.map((bot) => {
    const state = bot.switchedOffAt
      ? ({ tone: "neutral", word: "shell.mybots.off" } as const)
      : bot.status && STATES[bot.status];
    return {
      id: bot.grn,
      name: bot.displayName ?? bot.name,
      avatar: <BotLookAvatar name={bot.grn} size={32} />,
      dot: state && (
        <StatusDot
          tone={state.tone}
          label=""
          working={!bot.switchedOffAt && bot.status === "working"}
        />
      ),
      word: state ? t(state.word) : "",
      where: bot.pcName ?? undefined,
      place: bot.pcName && (
        <PlaceTag place="pc" label={bot.pcName} title={bot.pcName} />
      ),
    };
  });
  return (
    <div className="flex flex-col gap-6">
      <PageHeader title={t("shell.menu.mybots")} count={bots.length} />
      {bots.length === 0 ? (
        <EmptyState
          title={t("shell.mybots.none")}
          description={t("shell.mybots.howto")}
        />
      ) : (
        <BotWords>
          <BotsTable groups={[{ rows }]} />
        </BotWords>
      )}
    </div>
  );
}
