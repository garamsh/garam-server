"use client";

import { Star } from "lucide-react";
import { useEffect } from "react";

import { Button } from "@garam/design/ui/button";

import { useStarred } from "./starred";

/**
 * Stars a bot into the sidebar's Starred group, or takes it out. It
 * stands on the bot's page, so it also gives a starred bot the name the
 * page shows.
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
  const { known, starred, toggle, rename } = useStarred(org);
  const on = starred.some((bot) => bot.id === id);
  useEffect(() => {
    rename({ id, name });
  });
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
