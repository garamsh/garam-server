"use client";

import { StatusDot, type StatusTone } from "@/components/status-dot";
import type { PersonalBot } from "@/features/orgs";
import { useTranslator } from "@/lib/messages/locale-context";
import { BotsEmpty } from "@garam/design/bots/empty.tsx";
import { BotAvatar } from "@garam/design/components/bot-avatar";
import { PlaceTag } from "@garam/design/bots/profile.tsx";
import { BotsTable } from "@garam/design/bots/table.tsx";
import { modelLabel } from "@garam/design/lib/models";

import { BotWords } from "../../_components/bot-words";
import { ScreenPage } from "../../_components/screen-page";
import { useMyBots } from "./use-my-bots";

const STATES = {
  working: { tone: "ok", word: "shell.mybots.working" },
  online: { tone: "ok", word: "shell.mybots.online" },
  away: { tone: "warn", word: "people.presence.away" },
  offline: { tone: "neutral", word: "people.presence.offline" },
} as const satisfies Record<string, { tone: StatusTone; word: string }>;

// The engines a PC runs bots on, by the names their makers give them.
const ENGINES: Record<string, string> = {
  "claude-code": "Claude Code",
  codex: "Codex",
  opencode: "opencode",
  antigravity: "Google Antigravity",
  pi: "pi",
};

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
      avatar: <BotAvatar botId={bot.grn} size={28} />,
      dot: state && (
        <StatusDot
          tone={state.tone}
          label=""
          working={!bot.switchedOffAt && bot.status === "working"}
        />
      ),
      word: state ? t(state.word) : "",
      // The model alone (garam ADR-0412), and the engine's own where
      // none is set; nothing of a PC that has not said.
      ai:
        bot.ai &&
        (bot.ai.model
          ? modelLabel(bot.ai.model).name
          : t("shell.mybots.engineOwn", {
              engine: ENGINES[bot.ai.engine] ?? bot.ai.engine,
            })),
      where: bot.pcName ?? undefined,
      place: bot.pcName && (
        <PlaceTag place="pc" label={bot.pcName} title={bot.pcName} />
      ),
    };
  });
  return (
    <ScreenPage title={t("shell.menu.mybots")} count={bots.length}>
      {bots.length === 0 ? (
        <BotsEmpty line={t("shell.mybots.howto")} />
      ) : (
        <BotWords>
          <BotsTable groups={[{ rows }]} />
        </BotWords>
      )}
    </ScreenPage>
  );
}
