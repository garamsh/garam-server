import { isRedirectError } from "next/dist/client/components/redirect-error";

import { lookupChatBots, lookupStatuses } from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

import { clusterStandings } from "../../console/_components/bot-states";
import { settle } from "../../console/_components/read-chats";
import { fromElsewhere } from "@/lib/request-origin";

import { answer } from "../answer";

/** How long one organization's read is waited for. */
const DEADLINE_MS = 5_000;

/**
 * Who is online or at work in the organization `org` names, by GRN
 * (`who`), why each of its cluster bots stands as it does (`why`) and
 * how those somebody chose a look for are drawn (`looks`);
 * null where presence was not read in time or the caller may not ask. A
 * browser sends GETs side by side, so a slow organization holds back
 * neither the others nor the screen's Server Actions, which it sends
 * one at a time. It carries no CORS header, refuses a request another
 * site started, and answers a session the backend does not take 401.
 */
export async function GET(request: Request): Promise<Response> {
  if (fromElsewhere(request)) return answer(null, 403);
  const org = new URL(request.url).searchParams.get("org");
  if (!org) return answer(null, 400);
  try {
    const signal = AbortSignal.timeout(DEADLINE_MS);
    const [read, bots] = await Promise.all([
      settle(lookupStatuses(org, signal)),
      settle(lookupChatBots(org, signal)),
    ]);
    if (read?.status !== "ok") return answer(null);
    const standings = await clusterStandings(
      org,
      bots?.status === "ok" ? bots.data : [],
      read.data,
      translator(await readLocale()),
    );
    const who = Object.fromEntries(read.data);
    const why: Record<string, string> = {};
    for (const [grn, { status, label }] of standings) {
      who[grn] = status;
      why[grn] = label;
    }
    const looks = Object.fromEntries(
      (bots?.status === "ok" ? bots.data : []).flatMap((bot) =>
        bot.look ? [[bot.grn, bot.look]] : [],
      ),
    );
    return answer({ who, why, looks });
  } catch (error) {
    if (isRedirectError(error)) return answer(null, 401);
    throw error;
  }
}
