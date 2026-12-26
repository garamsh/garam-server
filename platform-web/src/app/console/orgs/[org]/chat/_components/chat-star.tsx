"use client";

import { StarIcon } from "lucide-react";

import { useTranslator } from "@/lib/messages/locale-context";
import { Button } from "@garam/design/ui/button";

import { useChatStars } from "../../../../_components/chat-stars";

/** The star in a chat's head; a phone stars from the list's row. */
export function ChatStar({ me, grn }: { me: string; grn: string }) {
  const t = useTranslator();
  const stars = useChatStars(me);
  const on = stars.all.includes(grn);
  return (
    <Button
      variant="ghost"
      size="icon"
      aria-label={t("chat.star")}
      aria-pressed={on}
      className="text-muted-foreground max-md:hidden"
      onClick={() => stars.toggle(grn)}
    >
      <StarIcon aria-hidden className={on ? "fill-current text-primary" : ""} />
    </Button>
  );
}
