"use client";

import { useParams, useSearchParams } from "next/navigation";

import { LastRead } from "../../../_components/last-read";
import { chatAbout } from "../../../_components/last-read-about";
import { ChatThreadSkeleton } from "../../../_components/page-skeletons";

/**
 * A chat as it was read last, drawn as soon as it is pressed. One not
 * read yet shows an open conversation's frame; with none open the pane
 * is left empty, as what stands there is read first.
 */
export default function ChatLoading() {
  const { org } = useParams<{ org: string }>();
  const query = useSearchParams();
  const open = query.get("with");
  return (
    <LastRead
      about={chatAbout(org, open, query.get("page"))}
      otherwise={
        open === null ? <div className="h-dvh" /> : <ChatThreadSkeleton />
      }
    />
  );
}
