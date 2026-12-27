import { StatusDot, type StatusTone } from "@/components/status-dot";
import type { PresenceStatus } from "@/features/orgs";
import { cn } from "@garam/design/lib/class-names";

const TONE: Record<PresenceStatus, StatusTone> = {
  online: "ok",
  away: "warn",
  offline: "neutral",
};

const DOT: Record<PresenceStatus, string> = {
  online: "bg-ok",
  away: "bg-warn",
  offline: "bg-muted-foreground/60",
};

/**
 * Whether a member or bot is online, away or offline as a dot and its
 * word (ADR-0278): the word carries the meaning, so it reads the same
 * without colour. `compact` keeps the word for assistive technology
 * alone, for a row that already says whose dot it is.
 */
export function PresenceDot({
  status,
  label,
  compact = false,
  className,
}: {
  status: PresenceStatus;
  label: string;
  compact?: boolean;
  className?: string;
}) {
  if (!compact) return <StatusDot tone={TONE[status]} label={label} />;
  return (
    <span data-presence={status} className={cn("inline-flex", className)}>
      <span
        aria-hidden
        className={cn("size-2 shrink-0 rounded-full", DOT[status])}
      />
      <span className="sr-only">{label}</span>
    </span>
  );
}
