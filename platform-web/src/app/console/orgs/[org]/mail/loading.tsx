"use client";

import { useParams, useSearchParams } from "next/navigation";

import { LastRead } from "../../../_components/last-read";
import { inboxAbout } from "../../../_components/last-read-about";
import { RowsLoading } from "../../../_components/tasks/rows-loading";

/**
 * The Inbox as it was read last, drawn as soon as it is pressed, and its
 * rows' shape where it was not read yet (ADR-0442).
 */
export default function InboxLoading() {
  const { org } = useParams<{ org: string }>();
  const query = useSearchParams();
  return (
    <LastRead
      about={inboxAbout(org, query.get("page"), query.get("only"))}
      otherwise={
        <div data-fill data-pinned className="h-dvh p-2 md:w-105">
          <RowsLoading />
        </div>
      }
    />
  );
}
