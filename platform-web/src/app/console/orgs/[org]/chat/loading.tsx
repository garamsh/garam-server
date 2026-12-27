"use client";

import { useSearchParams } from "next/navigation";

import { ChatThreadSkeleton } from "../../../_components/page-skeletons";

/**
 * An open conversation's frame, drawn as soon as it is pressed. With
 * none open the pane is left empty: what stands there is read first.
 */
export default function ChatLoading() {
  const open = useSearchParams().has("with");
  return open ? <ChatThreadSkeleton /> : <div className="h-dvh" />;
}
