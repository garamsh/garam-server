"use client";

import { useRouter } from "next/navigation";
import { useEffect } from "react";

import { dropNewDrawer, takeNewDrawer, useNewPage } from "./new-page";
import { useShellCowork } from "./report";

/**
 * Makes the drawer the sidebar's Cowork row asked for. Where the tree
 * could not be read the request is dropped, so no later visit makes it.
 */
export function AskedDrawer({ org, read }: { org: string; read: boolean }) {
  const router = useRouter();
  const shell = useShellCowork();
  const create = useNewPage(org, shell, (href) => router.push(href));
  useEffect(() => {
    if (!read) dropNewDrawer();
    else if (shell && takeNewDrawer(org)) void create(true);
  }, [org, read, shell, create]);
  return null;
}
