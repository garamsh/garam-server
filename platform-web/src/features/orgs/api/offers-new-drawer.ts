"use server";

import { z } from "zod";

import { checkPermissions } from "@/lib/permission-check";

import { lookupCoworkPageTree } from "./cowork";

/**
 * Whether the sidebar's Cowork row offers a new drawer: the server keeps
 * drawers and does not refuse the caller the write. Asked when the menu
 * opens, outside Cowork, where its layout has reported neither.
 */
export async function offersNewDrawer(org: string): Promise<boolean> {
  const slug = z.string().min(1).parse(org);
  const [tree, permissions] = await Promise.all([
    lookupCoworkPageTree(slug, { withoutTasks: true }),
    checkPermissions(slug, { write: { action: "iam:document.write" } }),
  ]);
  return (
    tree.status === "ok" &&
    tree.data.drawers === true &&
    permissions.get("write") !== "denied"
  );
}
