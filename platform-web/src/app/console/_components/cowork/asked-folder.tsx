"use client";

import { useRouter } from "next/navigation";
import { useEffect } from "react";

import { dropNewFolder, takeNewFolder, useNewPage } from "./new-page";
import { useShellCowork } from "./report";

/**
 * Makes the folder the sidebar's Cowork row asked for. Where the tree
 * could not be read the request is dropped, so no later visit makes it.
 */
export function AskedFolder({ org, read }: { org: string; read: boolean }) {
  const router = useRouter();
  const shell = useShellCowork();
  const create = useNewPage(org, shell, (href) => router.push(href));
  useEffect(() => {
    if (!read) dropNewFolder();
    else if (shell && takeNewFolder(org)) void create(true);
  }, [org, read, shell, create]);
  return null;
}
