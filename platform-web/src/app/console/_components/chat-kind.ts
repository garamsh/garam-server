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
