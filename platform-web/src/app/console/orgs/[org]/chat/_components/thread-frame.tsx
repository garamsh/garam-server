"use client";

import { MemberMark, type MarkKind } from "@/components/member-mark";

import {
  BotProfilePanel,
  useBotProfile,
  type BotProfile,
} from "../../../../_components/bot-profile";

/**
 * The open conversation with its header. Where the other end is a bot,
 * its name is a button that opens the bot's profile beside the
 * conversation and closes it again (garam ADR-0365); the panel is the
 * one Bots opens.
 */
export function ThreadFrame({
  name,
  heading,
  caption,
  mark,
  profile,
  children,
}: {
  name: string;
  /** The header's title: the name, or the group's with its `#`. */
  heading: string;
  caption: string | null;
  mark: MarkKind;
  /** The bot's profile; none where the other end is not a bot. */
  profile: BotProfile | null;
  children: React.ReactNode;
}) {
  const panel = useBotProfile();
  const shown = profile !== null && panel.grn === profile.grn;
  return (
    <div className="flex items-start gap-6">
      <div className="flex min-w-0 flex-1 flex-col gap-4">
        <header className="flex items-center gap-3 border-b pb-3">
          <MemberMark kind={mark} name={name} />
          <div className="flex min-w-0 flex-col">
            <h2 className="truncate text-lg font-semibold">
              {profile ? (
                <button
                  type="button"
                  data-bot-opener={profile.grn}
                  aria-expanded={shown}
                  onClick={(event) =>
                    shown
                      ? panel.close()
                      : panel.open(profile.grn, event.currentTarget)
                  }
                  className="max-w-full truncate rounded-sm outline-none hover:underline focus-visible:ring-3 focus-visible:ring-ring/50"
                >
                  {heading}
                </button>
              ) : (
                heading
              )}
            </h2>
            {caption && (
              <p className="text-sm text-muted-foreground">{caption}</p>
            )}
          </div>
        </header>
        {children}
      </div>
      {shown && (
        <BotProfilePanel
          key={profile.grn}
          profile={profile}
          onClose={panel.close}
        />
      )}
    </div>
  );
}
