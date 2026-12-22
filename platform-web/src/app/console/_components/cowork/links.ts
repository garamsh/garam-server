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
