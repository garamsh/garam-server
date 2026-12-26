import { isRedirectError } from "next/dist/client/components/redirect-error";

import type { UnreadMessages } from "@garam/design/chat/message-toasts.tsx";

import { getSession } from "@/features/auth";
import { readNotifications } from "@/features/auth/actions";
import { lookupMyChats, slugFromGrn } from "@/features/orgs";

import { chatKind, madeByServer } from "../../console/_components/chat-kind";
import { settle } from "../../console/_components/read-chats";
import { fromElsewhere } from "@/lib/request-origin";

import { answer } from "../answer";

/**
 * What a poll of the unread chats answers: whose they are, whether the
 * person has the "Chat" notifications on, and, where they do, the chats.
 */
export type ConsoleUnread = UnreadMessages & {
  account: string;
  wanted: boolean;
};

/**
 * The caller's unread chats with bots in every organization, as the
 * notices of new messages read them; null where they were not read. No
 * chat is read for a person who has those notices off. A browser polls
 * it, so it is a GET and not a Server Action, which would hold back the
 * screen's own. It carries no CORS header, refuses a request another
 * site started, and answers a session the backend does not take 401.
 */
export async function GET(request: Request): Promise<Response> {
  if (fromElsewhere(request)) return answer(null, 403);
  try {
    const session = await settle(getSession());
    if (session?.status === "signed-out") return answer(null, 401);
    if (session?.status !== "signed-in") return answer(null);
    const account = session.user.grn;
    const choices = await settle(readNotifications());
    if (choices?.status !== "ok") return answer(null);
    if (!choices.notifications.chats) {
      return answer({
        account,
        wanted: false,
        chats: [],
        sources: [],
      } satisfies ConsoleUnread);
    }
    const read = await settle(lookupMyChats());
    if (read?.status !== "ok") return answer(null);
    const unread: ConsoleUnread = {
      account,
      wanted: true,
      chats: read.data.conversations.flatMap((c) => {
        // The name the list of chats shows: the one a person gave the
        // chat first. A bot's identifier is never shown as its name.
        const name =
          c.name ||
          (c.withName ?? (madeByServer(c.with) ? "" : slugFromGrn(c.with)));
        if (!name || !c.last || !c.unread || c.archived || c.gone) return [];
        if (c.group || chatKind(c.with) !== "agent") return [];
        return [
          {
            bot: c.with,
            name,
            message: c.last.id,
            body: c.last.body,
            fromBot: c.last.sender === c.with,
            source: c.org,
          },
        ];
      }),
      sources: (read.data.orgs ?? [])
        .filter((org) => org.state === "read")
        .map((org) => org.org),
    };
    return answer(unread);
  } catch (error) {
    if (isRedirectError(error)) return answer(null, 401);
    throw error;
  }
}
