"use client";

import { Star } from "lucide-react";
import { useEffect, useId } from "react";

import { useTranslator } from "@/lib/messages/locale-context";

import { Button } from "@garam/design/ui/button";

import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@garam/design/ui/tooltip";

import { useStarred } from "./starred";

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
  const t = useTranslator();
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
            aria-label={t("shared.star", { name })}
            onClick={(event) => event.preventDefault()}
            className="cursor-not-allowed opacity-50"
          >
            <Star aria-hidden />
          </Button>
        </TooltipTrigger>
        <TooltipContent className="max-w-xs">
          {t("shared.starUnread")}
        </TooltipContent>
        <span id={reasonId} className="sr-only">
          {t("shared.starUnread")}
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
      aria-label={t("shared.star", { name })}
      onClick={() => toggle({ id, name })}
    >
      <Star aria-hidden className={on ? "fill-current" : undefined} />
    </Button>
  );
}
