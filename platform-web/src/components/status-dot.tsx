import type { StatusTone } from "@garam/design/lib/bot-status";
import { cn } from "@garam/design/lib/utils";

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
 * status reads the same without colour; the dot is decoration.
 * `compact` keeps the label for assistive technology alone, for a row
 * that already says whose dot it is.
 */
export function StatusDot({
  tone,
  label,
  className,
  compact = false,
}: {
  tone: StatusTone;
  label: string;
  className?: string;
  compact?: boolean;
}) {
  return (
    <span
      data-tone={tone}
      className={cn(
        "inline-flex items-center gap-1.5 text-sm whitespace-nowrap",
        className,
      )}
    >
      <span
        aria-hidden
        className={cn("size-2 shrink-0 rounded-full", DOT[tone])}
      />
      {compact ? <span className="sr-only">{label}</span> : label}
    </span>
  );
}
