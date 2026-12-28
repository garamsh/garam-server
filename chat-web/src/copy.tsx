// A text of the owner's that may be lost, with a button that copies it.

import { Check } from "lucide-react";

import { useCopy } from "@garam/design/hooks/use-copy";
import { Button } from "@garam/design/ui/button";

import { OUTLINE } from "./card";
import type { Words } from "./words";

export function Kept({
  words,
  text,
  short,
  onDiscard,
}: {
  words: Words;
  text: string;
  /** Only its first lines are shown, and the whole is copied. */
  short?: boolean;
  onDiscard?: () => void;
}) {
  const { outcome, copy } = useCopy(text);
  return (
    <li className="flex items-start gap-2 rounded-[10px] bg-muted p-2 pl-3 text-foreground">
      <p
        className={`min-w-0 flex-1 self-center whitespace-pre-wrap wrap-anywhere ${short ? "line-clamp-3" : "max-h-32 overflow-y-auto"}`}
      >
        {text}
      </p>
      <div className="flex shrink-0 flex-col gap-1">
        <Button
          variant="outline"
          className={`${OUTLINE} h-11 min-w-14`}
          aria-label={words.copy}
          onClick={() => void copy()}
        >
          {outcome === "copied" ? <Check aria-hidden /> : words.copy}
        </Button>
        {onDiscard && (
          <Button variant="ghost" className="h-11" onClick={onDiscard}>
            {words.discard}
          </Button>
        )}
      </div>
    </li>
  );
}
