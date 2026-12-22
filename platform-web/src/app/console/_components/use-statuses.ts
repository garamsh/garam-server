"use client";

import { useEffect, useState } from "react";

import type { FaceStatus } from "@/features/orgs";

import { readStatuses } from "./read-statuses";

export const STATUS_MS = 30_000;
/** How long a status that is not read again is still shown (ADR-0398). */
export const STALE_MS = 90_000;

type Read = { at: number; who: Record<string, FaceStatus> };

/**
 * How someone stands in an organization, read again while the tab is on
 * show; undefined where that is not known. One who is not listed by an
 * organization that was read is offline.
 */
export function useStatuses(orgs: readonly string[]) {
  const [reads, setReads] = useState<Record<string, Read>>({});
  const asked = [...new Set(orgs)].sort().join(",");
  useEffect(() => {
    if (!asked) return;
    let gone = false;
    const ask = async () => {
      const answer = await readStatuses(asked.split(",")).catch(() => ({}));
      if (gone) return;
      const at = Date.now();
      setReads((held) =>
        Object.fromEntries([
          ...Object.entries(held).filter(([, read]) => at - read.at < STALE_MS),
          ...Object.entries(answer).map(([org, who]) => [org, { at, who }]),
        ]),
      );
    };
    void ask();
    const timer = window.setInterval(() => {
      if (document.visibilityState === "visible") void ask();
    }, STATUS_MS);
    return () => {
      gone = true;
      window.clearInterval(timer);
    };
  }, [asked]);
  return (org: string, grn: string): FaceStatus | undefined =>
    reads[org] ? (reads[org].who[grn] ?? "offline") : undefined;
}
