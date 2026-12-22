import {
  FileText,
  MessagesSquare,
  Paperclip,
  PenTool,
  type LucideIcon,
} from "lucide-react";

import type { CoworkPageKind } from "@/features/orgs";

/** Each kind of page's icon. */
export const TYPE_ICON: Record<CoworkPageKind, LucideIcon> = {
  page: FileText,
  chat_room: MessagesSquare,
  file: Paperclip,
  canvas: PenTool,
};

/** The base path of an organization's Cowork, or of one page in it. */
export function coworkHref(org: string, id?: string): string {
  const base = `/console/orgs/${org}/cowork`;
  return id ? `${base}/${encodeURIComponent(id)}` : base;
}

/** The page a conversation is on: an organization's, or one shared. */
export type ConversationPage =
  { org: string; page: string } | { share: string };

/**
 * The address that opens a page at the conversation a comment is in. It
 * holds IDs and no word of the page or the comment (ADR-0379).
 */
export function conversationHref(
  of: ConversationPage,
  comment: string,
): string {
  const base =
    "share" in of
      ? `/console/documents/${encodeURIComponent(of.share)}`
      : coworkHref(of.org, of.page);
  return `${base}?comment=${encodeURIComponent(comment)}`;
}
