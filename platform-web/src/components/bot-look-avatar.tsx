import { BotAvatar } from "@garam/design/components/bot-avatar";
import { cn } from "@garam/design/lib/utils";

/**
 * The character a bot is drawn as on its round ground: the one its name
 * picks, as the desktop draws it, so a bot is the same character
 * wherever it is listed.
 */
export function BotLookAvatar({
  name,
  size,
  className,
}: {
  name: string;
  size: number;
  className?: string;
}) {
  return (
    <BotAvatar
      botId={name}
      size={size}
      className={cn("rounded-full bg-muted dark:bg-foreground/90", className)}
    />
  );
}
