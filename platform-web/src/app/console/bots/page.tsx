import type { Metadata } from "next";

import { lookupPersonalBots } from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

import { ApiUnreachable } from "../_components/api-unreachable";
import { ScreenPage } from "../_components/screen-page";
import { MyBots } from "./_components/my-bots";

/** Head metadata for the person's bots, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("shell.menu.mybots") };
}

/**
 * The bots that are the signed-in person's own (ADR-0399), of no
 * organization. They are made on the person's computer, so the screen
 * lists them and offers no way to make one.
 */
export default async function MyBotsPage({
  searchParams,
}: {
  // `bot` names the bot whose profile is open, by its identifier.
  searchParams: Promise<{ bot?: string }>;
}) {
  const t = translator(await readLocale());
  const read = await lookupPersonalBots();
  if (read.status !== "ok") {
    return (
      <ScreenPage title={t("shell.menu.mybots")}>
        <ApiUnreachable subject={t("shell.mybots.subject")} />
      </ScreenPage>
    );
  }
  const { bot } = await searchParams;
  return <MyBots bots={read.data.bots} open={bot} />;
}
