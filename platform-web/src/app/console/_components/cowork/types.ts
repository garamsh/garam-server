import {
  Archive,
  Calendar,
  FileText,
  MessagesSquare,
  Paperclip,
  PenTool,
  SquareCheckBig,
  type LucideIcon,
} from "lucide-react";

import type { CoworkNode, CoworkNodeType } from "@/features/orgs";

/** Each node type's icon, as mockup 14's icon board draws it. */
export const TYPE_ICON: Record<CoworkNodeType, LucideIcon> = {
  drawer: Archive,
  page: FileText,
  chat_room: MessagesSquare,
  schedule: Calendar,
  todo: SquareCheckBig,
  file: Paperclip,
  canvas: PenTool,
};

/**
 * Every node type, in the order the type picker offers them (mockup 14
 * screen 08). It is read from the icon record, which the type checker
 * keeps whole, so a client module needs nothing from the orgs feature's
 * server-only `index.ts` to list them.
 */
export const NODE_TYPES = Object.keys(TYPE_ICON) as CoworkNodeType[];

/** How deep drawers nest (ADR-0287 decision 3). */
export const MAX_DEPTH = 3;

/** How many names a path has; `""`, the top, has none. */
export function depthOf(path: string): number {
  return path === "" ? 0 : path.split("/").length;
}

/** The tree's view of a node: what the column and the dialogs need. */
export type TreeNode = {
  id: string;
  path: string;
  parent: string;
  name: string;
  type: CoworkNodeType;
  reserved?: "trash" | "memory";
  defaultType?: CoworkNodeType;
};

/** The base path of an organization's Cowork. */
export function coworkHref(org: string, id?: string): string {
  const base = `/console/orgs/${org}/cowork`;
  return id ? `${base}/${encodeURIComponent(id)}` : base;
}

/** The tree's view of a node the platform answered with. */
export function treeNode(node: CoworkNode): TreeNode {
  return {
    id: node.id,
    path: node.path,
    parent: node.parent,
    name: node.name,
    type: node.type,
    ...(node.reserved ? { reserved: node.reserved } : {}),
    ...(node.drawer?.defaultType
      ? { defaultType: node.drawer.defaultType }
      : {}),
  };
}
