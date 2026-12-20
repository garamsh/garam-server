"use client";

import { StatusDot, type StatusTone } from "@/components/status-dot";
import type { PolicyStatus } from "@/features/orgs";
import type { MessageKey } from "@/lib/messages";
import { useTranslator } from "@/lib/messages/locale-context";

/** A policy's lifecycle state, as the catalogue key of its word. */
export const POLICY_STATUS_LABEL: Record<PolicyStatus, MessageKey> = {
  draft: "permissions.status.draft",
  active: "permissions.status.active",
};

// Only an active policy takes part in decisions, so only it reads as
// live; a draft is inert.
const TONE: Record<PolicyStatus, StatusTone> = {
  active: "ok",
  draft: "neutral",
};

/** A policy's lifecycle state, as a dot and its word. */
export function PolicyStatus({ status }: { status: PolicyStatus }) {
  const t = useTranslator();
  return (
    <StatusDot tone={TONE[status]} label={t(POLICY_STATUS_LABEL[status])} />
  );
}
