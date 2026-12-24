import type { ShellChat } from "./org-shell";

import type { MarkKind } from "@/components/member-mark";
import { parseGrn } from "@/lib/grn";

/**
 * What the other end of a chat is, as its GRN names it: a group is
 * `grn:acme/iam/group/eng`, a person `grn:root/iam/user/ada`, and
 * anything else that chats is a bot.
 */
export function chatKind(grn: string): MarkKind {
  const parsed = parseGrn(grn);
  if (parsed?.service !== "iam") return "agent";
  if (parsed.serviceType === "group") return "team";
  return parsed.serviceType === "user" ? "person" : "agent";
}

/**
 * Whether the bot is one registered from a person's own computer: the
 * identifiers that begin with `reg-` are those, and only those
 * (migration 000190). Nothing tells such a computer to forget a chat.
 */
export function onOwnPc(grn: string): boolean {
  return parseGrn(grn)?.identifier.startsWith("reg-") ?? false;
}

/**
 * Whether the bot's identifier is one the server made (`decl-` for one
 * declared on a cluster, `reg-` for one of a person's computer), which
 * says nothing to a reader.
 */
export function madeByServer(grn: string): boolean {
  return /^(decl|reg)-/.test(parseGrn(grn)?.identifier ?? "");
}

/**
 * What a chat is called: the caller's own name for it, else the other
 * one's, and a bot that left none as a bot, or a deleted one.
 */
export function chatTitle(
  chat: Pick<ShellChat, "name" | "named" | "gone">,
  t: (key: "chat.gone" | "chat.aBot") => string,
): string {
  return chat.named ?? (chat.name || t(chat.gone ? "chat.gone" : "chat.aBot"));
}
