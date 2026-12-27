import { StatusMark } from "@garam/design/components/status-mark";
import type { StatusTone } from "@garam/design/lib/bot-status";
import { cn } from "@garam/design/lib/class-names";

export type { StatusTone };

const DOT: Record<StatusTone, string> = {
  ok: "bg-ok",
  warn: "bg-warn",
  danger: "bg-danger",
  info: "bg-info",
  accent: "bg-brand",
  neutral: "bg-muted-foreground/60",
};

/**
 * A status as a dot and a label. The label carries the meaning, so the
 * status reads the same without colour; the dot is decoration. `working`
 * draws the turning ring of a bot at work in its place (ADR-0398).
 */
export function StatusDot({
  tone,
  label,
  working = false,
  className,
}: {
  tone: StatusTone;
  label: string;
  working?: boolean;
  className?: string;
}) {
  return (
    <span
      data-tone={tone}
      className={cn(
        "inline-flex items-center gap-1.5 text-sm whitespace-nowrap",
        className,
      )}
    >
      {working ? (
        <span aria-hidden className="inline-flex shrink-0">
          <StatusMark kind="bot" status="working" label={label} />
        </span>
      ) : (
        <span
          aria-hidden
          className={cn("size-2 shrink-0 rounded-full", DOT[tone])}
        />
      )}
      {label}
    </span>
  );
}
