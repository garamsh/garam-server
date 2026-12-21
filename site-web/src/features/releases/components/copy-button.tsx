"use client";

import { Check, Copy } from "lucide-react";
import { useState } from "react";

import { Button } from "@garam/design/ui/button";

/**
 * Copies `value` to the clipboard, and says so on its own face for two
 * seconds: a checksum is compared, not read, so copying it is the way
 * it is used.
 */
export function CopyButton({
  value,
  label,
  copied,
}: {
  value: string;
  /** The button's accessible name before and after the copy. */
  label: string;
  copied: string;
}) {
  const [done, setDone] = useState(false);
  return (
    <Button
      type="button"
      variant="ghost"
      size="icon"
      aria-label={done ? copied : label}
      title={done ? copied : label}
      onClick={async () => {
        await navigator.clipboard.writeText(value);
        setDone(true);
        setTimeout(() => setDone(false), 2000);
      }}
      className="shrink-0 text-muted-foreground hover:text-foreground"
    >
      {done ? <Check aria-hidden /> : <Copy aria-hidden />}
    </Button>
  );
}
