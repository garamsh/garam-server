// A text of the owner's that may be lost, with a button that copies it.

import { Button } from "@garam/design/ui/button";

import { OUTLINE } from "./card";
import type { Words } from "./words";

export function Kept({
  words,
  text,
  onDiscard,
}: {
  words: Words;
  text: string;
  onDiscard?: () => void;
}) {
  return (
    <li className="rounded-[10px] bg-muted px-3 py-2 text-foreground">
      <p className="max-h-32 overflow-y-auto whitespace-pre-wrap wrap-anywhere">
        {text}
      </p>
      <div className="flex justify-end gap-2">
        <Button
          variant="outline"
          className={`${OUTLINE} h-11`}
          onClick={() => void navigator.clipboard.writeText(text)}
        >
          {words.copy}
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
