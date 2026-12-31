"use client";

import { Check, Copy } from "lucide-react";
import { useId } from "react";

import { Button } from "@garam/design/ui/button";
import { useCopy } from "@garam/design/hooks/use-copy";
import { useTranslator } from "@/lib/messages/locale-context";
import { cn } from "@garam/design/lib/class-names";

/**
 * An identifier shown in mono with a control that copies it: an
 * object's id, an endpoint, a key fingerprint. Not for a secret —
 * a value shown once is `SecretReveal`'s.
 */
export function CopyField({
  label,
  value,
  hideLabel = false,
  className,
}: {
  /** What the value is; it names the copy control too. */
  label: string;
  value: string;
  /** Keep the label for assistive technology only, as in a header. */
  hideLabel?: boolean;
  className?: string;
}) {
  const id = useId();
  const { outcome, copy } = useCopy(value);
  const t = useTranslator();

  return (
    // The group carries the label: `code` takes no name of its own
    // (ARIA prohibits naming that role).
    <div
      role="group"
      aria-labelledby={id}
      className={cn("flex min-w-0 flex-col gap-1", className)}
    >
      <span
        id={id}
        className={cn("text-muted-foreground", hideLabel && "sr-only")}
      >
        {label}
      </span>
      <div className="flex min-w-0 items-center gap-1">
        <code className="min-w-0 truncate rounded-md bg-muted px-1.5 py-0.5 font-mono text-table">
          {value}
        </code>
        <Button
          type="button"
          variant="ghost"
          size="icon-sm"
          aria-label={t("shared.copyLabel", { label: label.toLowerCase() })}
          onClick={copy}
        >
          {outcome === "copied" ? <Check className="text-ok" /> : <Copy />}
        </Button>
        <span aria-live="polite" className="text-xs text-muted-foreground">
          {outcome === "copied"
            ? t("shared.copied")
            : outcome === "failed"
              ? t("shared.copyFailed")
              : ""}
        </span>
      </div>
    </div>
  );
}
