"use client";

import { useEffect } from "react";

import { markChatRead } from "@/features/orgs/actions";

/**
 * Marks the conversation on show read up to the last message on screen,
 * and again when a newer one is shown. What arrived after the page was
 * drawn stays unread. Renders nothing; a conversation with nothing
 * unread, or nothing shown, asks for nothing.
 */
export function MarkRead({
  org,
  withGrn,
  unread,
  latest,
}: {
  org: string;
  withGrn: string;
  unread: number;
  /** The newest message shown: what the mark reaches, empty for none. */
  latest: string;
}) {
  useEffect(() => {
    if (unread > 0 && latest) void markChatRead(org, withGrn, latest);
  }, [org, withGrn, unread, latest]);
  return null;
}
