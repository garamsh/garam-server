import { isRedirectError } from "next/dist/client/components/redirect-error";

import type { UnreadMessages } from "@garam/design/chat/message-toasts.tsx";

import { lookupMyChats, slugFromGrn } from "@/features/orgs";

import { chatKind, madeByServer } from "../../console/_components/chat-kind";
import { settle } from "../../console/_components/read-chats";
import { answer, fromElsewhere } from "../answer";

/**
 * The caller's unread chats with bots in every organization, as the
 * notices of new messages read them; null where they were not read. A
 * browser polls it, so it is a GET and not a Server Action, which would
 * hold back the screen's own. It carries no CORS header, refuses a
 * request another site started, and answers a session the backend does
 * not take 401.
 */
export async function GET(request: Request): Promise<Response> {
  if (fromElsewhere(request)) return answer(null, 403);
  try {
    const read = await settle(lookupMyChats());
    if (read?.status !== "ok") return answer(null);
    const unread: UnreadMessages = {
      chats: read.data.conversations.flatMap((c) => {
        // A bot's identifier is never shown as its name.
        const name =
          c.withName ?? (madeByServer(c.with) ? "" : slugFromGrn(c.with));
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
