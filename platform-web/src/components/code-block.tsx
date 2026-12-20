"use client";

import { Check, Copy } from "lucide-react";

import { useCopy } from "@/hooks/use-copy";
import { useTranslator } from "@/lib/messages/locale-context";

/** A code block of a Markdown body, with a button that copies it. */
export function CodeBlock({ text }: { text: string }) {
  const t = useTranslator();
  const { outcome, copy } = useCopy(text);
  return (
    <div className="relative">
      <pre className="overflow-x-auto rounded-md border bg-muted p-3 pr-10 text-xs">
        <code>{text}</code>
      </pre>
      <button
        type="button"
        aria-label={t("shared.copyCode")}
        title={t("shared.copyCode")}
        onClick={() => void copy()}
        className="absolute top-1.5 right-1.5 rounded p-1 text-muted-foreground outline-none hover:text-foreground focus-visible:ring-3 focus-visible:ring-ring/50"
      >
        {outcome === "copied" ? <Check size={14} /> : <Copy size={14} />}
      </button>
    </div>
  );
}
