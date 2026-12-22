import { Bot } from "lucide-react";
import type { Metadata } from "next";

import { lookupPersonalBots } from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { BotAvatar } from "@garam/design/components/bot-avatar";

import { ApiUnreachable } from "../_components/api-unreachable";
import { EmptyState } from "../_components/empty-state";
import { PageHeader } from "../_components/page-header";

/** Head metadata for the person's bots, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("shell.menu.mybots") };
}

/**
 * The bots that are the signed-in person's own (ADR-0399), of no
 * organization. They are made on the person's computer, so the screen
 * lists them and offers no way to make one.
 */
export default async function MyBotsPage() {
  const t = translator(await readLocale());
  const read = await lookupPersonalBots();
  const header = <PageHeader title={t("shell.menu.mybots")} />;
  if (read.status !== "ok") {
    return (
      <div className="flex flex-col gap-6">
        {header}
        <ApiUnreachable subject={t("shell.mybots.subject")} />
      </div>
    );
  }
  const bots = read.data.bots;
  return (
    <div className="flex flex-col gap-6">
      {header}
      {bots.length === 0 ? (
        <EmptyState
          icon={Bot}
          title={t("shell.mybots.none")}
          description={t("shell.mybots.howto")}
        />
      ) : (
        <ul className="flex flex-col divide-y rounded-lg border">
          {bots.map((bot) => (
            <li key={bot.grn} className="flex items-center gap-3 p-4">
              <BotAvatar botId={bot.grn} size={36} className="shrink-0" />
              <span className="min-w-0 flex-1 truncate font-medium">
                {bot.name}
              </span>
              {bot.switchedOffAt && (
                <span className="text-sm text-muted-foreground">
                  {t("shell.mybots.off")}
                </span>
              )}
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
