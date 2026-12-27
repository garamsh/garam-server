"use client";

import { useHeldLook } from "@/hooks/use-held-look";
import { personInitials } from "@garam/design/lib/person-initials";
import { BotAvatar } from "@garam/design/components/bot-avatar";
import { lookOfAnswer, type AnsweredLook } from "@garam/design/lib/bot-look";
import { cn } from "@garam/design/lib/class-names";

/** What a mark stands for; each kind has a shape of its own. */
export type MarkKind = "person" | "agent" | "team";

/** The sizes a mark is drawn at, in pixels. */
const SIZE = {
  20: "size-5",
  22: "size-5.5",
  24: "size-6",
  28: "size-7",
  32: "size-8",
  36: "size-9",
  38: "size-9.5",
  44: "size-11 text-base",
  64: "size-16 text-lg",
} as const;

/**
 * A member's mark: a bot's character, or a person's or a team's initials
 * in its kind's shape. It is decoration; the name is always beside it.
 * A bot's character is the one its owner chose, else the one its GRN
 * picks, so renaming it keeps it.
 */
export function MemberMark({
  kind,
  grn,
  name,
  size = 24,
  look,
}: {
  kind: MarkKind;
  grn: string;
  name: string;
  size?: keyof typeof SIZE;
  look?: AnsweredLook | null;
}) {
  const held = useHeldLook(grn);
  const chosen = look ?? held;
  if (kind === "agent") {
    return (
      <BotAvatar
        botId={grn}
        look={chosen ? lookOfAnswer(chosen, grn) : undefined}
        size={size}
      />
    );
  }
  return (
    <span
      aria-hidden
      data-kind={kind}
      className={cn(
        "inline-flex shrink-0 items-center justify-center overflow-hidden border bg-muted text-caption leading-none font-medium whitespace-nowrap text-muted-foreground",
        kind === "person" ? "rounded-full" : "rounded-md border-dashed",
        SIZE[size],
      )}
    >
      {personInitials(name)}
    </span>
  );
}
