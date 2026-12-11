"use client";

import { Star } from "lucide-react";
import { useEffect, useId } from "react";

import { Button } from "@garam/design/ui/button";

import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@garam/design/ui/tooltip";

import { useStarred } from "./starred";

const REASON = "Your session could not be read. Reload to star this bot.";

/**
 * Stars a bot into the sidebar's Starred group, or takes it out. It
 * stands on the bot's page, so it also gives a starred bot the name the
 * page shows. When the session read failed it stays on the page,
 * inactive, and says why.
 */
export function StarButton({
  org,
  id,
  name,
}: {
  org: string;
  id: string;
  name: string;
}) {
  const { known, unreadable, starred, toggle, rename } = useStarred(org);
  const on = starred.some((bot) => bot.id === id);
  useEffect(() => {
    rename({ id, name });
  });
  const reasonId = useId();
  if (unreadable) {
    return (
      <Tooltip>
        <TooltipTrigger asChild>
          <Button
            type="button"
            variant="ghost"
            size="icon"
            aria-disabled="true"
            aria-describedby={reasonId}
            aria-label={`Star ${name}`}
            onClick={(event) => event.preventDefault()}
            className="cursor-not-allowed opacity-50"
          >
            <Star aria-hidden />
          </Button>
        </TooltipTrigger>
        <TooltipContent className="max-w-xs">{REASON}</TooltipContent>
        <span id={reasonId} className="sr-only">
          {REASON}
        </span>
      </Tooltip>
    );
  }
  return (
    <Button
      type="button"
      variant="ghost"
      size="icon"
      aria-pressed={on}
      disabled={!known}
      aria-label={`Star ${name}`}
      onClick={() => toggle({ id, name })}
    >
      <Star aria-hidden className={on ? "fill-current" : undefined} />
    </Button>
  );
}
