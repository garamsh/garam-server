"use client";

import { useRouter } from "next/navigation";
import { useEffect } from "react";

import { takeNewDrawer, useNewPage } from "./new-page";
import { useShellCowork } from "./report";

/** Makes the drawer the sidebar's Cowork row asked for. */
export function AskedDrawer({ org }: { org: string }) {
  const router = useRouter();
  const shell = useShellCowork();
  const create = useNewPage(org, shell, (href) => router.push(href));
  useEffect(() => {
    if (shell && takeNewDrawer(org)) void create(true);
  }, [org, shell, create]);
  return null;
}
