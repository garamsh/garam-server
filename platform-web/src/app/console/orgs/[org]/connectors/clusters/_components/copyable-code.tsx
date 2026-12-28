"use client";

import { Check, Copy } from "lucide-react";

import { Button } from "@garam/design/ui/button";
import { useCopy } from "@garam/design/hooks/use-copy";
import { useTranslator } from "@/lib/messages/locale-context";

/**
 * A value a person compares or pastes elsewhere — a key's fingerprint,
 * an image's digest or reference — shown as `shown` and copied whole.
 * `label` names it for the copy button: "Copy {label}".
 */
export function CopyableCode({
  value,
  shown,
  label,
}: {
  value: string;
  shown: string;
  label: string;
}) {
  const t = useTranslator();
  const { outcome, copy } = useCopy(value);
  return (
    <span className="flex min-w-0 items-center gap-1">
      <code className="font-mono text-xs wrap-anywhere" title={value}>
        {shown}
      </code>
      <Button
        type="button"
        variant="ghost"
        size="icon-xs"
        aria-label={t("shared.copyLabel", { label })}
        onClick={copy}
      >
        {outcome === "copied" ? <Check className="text-ok" /> : <Copy />}
      </Button>
    </span>
  );
}
