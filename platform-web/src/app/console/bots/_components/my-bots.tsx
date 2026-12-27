"use client";

import { EllipsisIcon } from "lucide-react";
import { useState } from "react";

import { StatusDot, type StatusTone } from "@/components/status-dot";
import type { PersonalBot } from "@/features/orgs";
import { useAddressItem } from "@/hooks/use-address";
import { slugFromGrn } from "@/lib/grn";
import { useTranslator } from "@/lib/messages/locale-context";
import { BotAvatar } from "@garam/design/components/bot-avatar";
import { PlaceTag } from "@garam/design/bots/profile.tsx";
import { BotsTable } from "@garam/design/bots/table.tsx";
import { Button } from "@garam/design/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@garam/design/ui/dropdown-menu";
import { lookOfAnswer } from "@garam/design/lib/bot-look";
import { modelLabel } from "@garam/design/lib/models";

import { BotProfilePanel, useBotProfile } from "../../_components/bot-profile";
import { BotWords } from "../../_components/bot-words";
import { ScreenPage } from "../../_components/screen-page";
import { ENGINES } from "../../_components/engine-names";
import { DeleteBot } from "./delete-bot";
import { useMyBots } from "./use-my-bots";

const STATES = {
  working: { tone: "ok", word: "shell.mybots.working" },
  online: { tone: "ok", word: "shell.mybots.online" },
  away: { tone: "warn", word: "people.presence.away" },
  offline: { tone: "neutral", word: "people.presence.offline" },
} as const satisfies Record<string, { tone: StatusTone; word: string }>;

// A personal bot's GRN, before its identifier.
const PERSONAL = "grn:root/iam/bot/";

// A bot as its owner chose it, or as its GRN picks where they did not.
function Face({ bot, size }: { bot: PersonalBot; size: number }) {
  return (
    <BotAvatar
      botId={bot.grn}
      look={bot.look && lookOfAnswer(bot.look, bot.grn)}
      size={size}
    />
  );
}

// No bot of one's own yet: they are made in the app, so the screen says
// so and leads to it.
function NoBots({ download }: { download: string }) {
  const t = useTranslator();
  return (
    <div className="flex flex-1 flex-col items-center justify-center gap-1.5 pb-48 text-center">
      <span aria-hidden className="mb-2.5 flex">
        <BotAvatar botId="no-bots" size={92} />
      </span>
      <p className="text-[1.0625rem] font-semibold">
        {t("shell.mybots.empty")}
      </p>
      <p className="mb-3.5 text-muted-foreground">{t("shell.mybots.howto")}</p>
      <Button asChild variant="outline" className="h-9.5 px-4">
        <a href={download}>{t("shell.mybots.download")}</a>
      </Button>
    </div>
  );
}

/**
 * The person's own bots, in the table the desktop lists bots in: how
 * each is, as the PC that runs it last said, and which PC that is. The
 * count and the empty screen follow the list as it is read again. A
 * row's name opens its profile, which the address names by the bot's
 * identifier; a bot of a PC that is gone is deleted from either.
 */
export function MyBots({
  bots: first,
  download,
}: {
  bots: PersonalBot[];
  /** Where the app that makes these bots is downloaded from. */
  download: string;
}) {
  const t = useTranslator();
  const read = useMyBots(first);
  // Deleted here, and gone before the list is read again.
  const [gone, setGone] = useState<ReadonlySet<string>>(new Set());
  const bots = read.filter((bot) => !gone.has(bot.grn));
  const address = useAddressItem("bot");
  const panel = useBotProfile({
    grn: address.value ? `${PERSONAL}${address.value}` : null,
    show: (grn) => address.open(slugFromGrn(grn)),
    hide: address.close,
  });
  const [deleting, setDeleting] = useState<PersonalBot>();
  const stateOf = (bot: PersonalBot) =>
    bot.switchedOffAt
      ? ({ tone: "neutral", word: "shell.mybots.off" } as const)
      : bot.status && STATES[bot.status];
  const nameOf = (bot: PersonalBot) => bot.displayName ?? bot.name;
  const rows = bots.map((bot) => {
    const state = stateOf(bot);
    const name = nameOf(bot);
    return {
      id: bot.grn,
      name,
      avatar: <Face bot={bot} size={28} />,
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
      menu: (
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button
              data-more
              variant="ghost"
              size="icon-sm"
              aria-label={t("shell.mybots.actions", { name })}
            >
              <EllipsisIcon aria-hidden />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" className="w-auto min-w-44">
            <DropdownMenuItem
              variant="destructive"
              onSelect={() => setDeleting(bot)}
            >
              {t("shell.mybots.delete")}
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      ),
    };
  });
  const shown = bots.find((bot) => bot.grn === panel.grn);
  const state = shown && stateOf(shown);
  return (
    <div className="flex min-h-0 flex-1 gap-6">
      <ScreenPage title={t("shell.menu.mybots")} count={bots.length}>
        {bots.length === 0 ? (
          <NoBots download={download} />
        ) : (
          <BotWords>
            <BotsTable
              groups={[{ rows }]}
              chosen={shown?.grn}
              choose={(id) =>
                panel.open(id, document.activeElement as HTMLElement)
              }
            />
          </BotWords>
        )}
      </ScreenPage>
      {shown && (
        <BotProfilePanel
          key={shown.grn}
          profile={{
            grn: shown.grn,
            name: nameOf(shown),
            state: state && { tone: state.tone, label: t(state.word) },
            detail: null,
            place: "pc",
            placeName: shown.pcName ?? null,
            owner: null,
            chatHref: null,
            settingsHref: null,
          }}
          avatar={<Face bot={shown} size={72} />}
          actions={
            <Button
              size="sm"
              variant="destructive"
              className="max-sm:h-11"
              onClick={() => setDeleting(shown)}
            >
              {t("shell.mybots.delete")}
            </Button>
          }
          onClose={panel.close}
        />
      )}
      {deleting && (
        <DeleteBot
          bot={deleting}
          close={() => setDeleting(undefined)}
          deleted={() => {
            setGone(new Set([...gone, deleting.grn]));
            if (panel.grn === deleting.grn) panel.close();
          }}
        />
      )}
    </div>
  );
}
