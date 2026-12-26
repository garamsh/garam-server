"use client";

import { useCallback } from "react";

import { tryPolicy } from "@/features/orgs/actions";

import { TryPolicy } from "./try-policy";

type Props = Omit<React.ComponentProps<typeof TryPolicy>, "ask" | "replaces">;

/**
 * The trial, asked of this organization. With `policy` the text is
 * tried in the place of that policy's default version.
 */
export function ConnectedTryPolicy({
  org,
  policy,
  ...props
}: Props & { org: string; policy?: string }) {
  const { kind, text } = props;
  const ask = useCallback(
    (question: Parameters<React.ComponentProps<typeof TryPolicy>["ask"]>[0]) =>
      tryPolicy(org, { kind, text, policy, ...question }),
    [org, kind, text, policy],
  );
  return <TryPolicy {...props} replaces={policy !== undefined} ask={ask} />;
}
