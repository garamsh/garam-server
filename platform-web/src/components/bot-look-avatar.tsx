import { BotAvatar } from "@garam/design/components/bot-avatar";

/**
 * The character a bot is drawn as: the one its name picks, on no ground
 * of its own, as the desktop draws it, so a bot is the same character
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
  return <BotAvatar botId={name} size={size} className={className} />;
}
