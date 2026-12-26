"use client";

import {
  createContext,
  Suspense,
  use,
  useContext,
  useEffect,
  useRef,
  useState,
  type ReactNode,
} from "react";

import { useTranslator } from "@/lib/messages/locale-context";
import {
  CHAT_FACE,
  chatFace,
  chatFoot,
  chatHead,
} from "@garam/design/chat/shape.ts";
import type { Said } from "@garam/design/chat/made.ts";
import { PanelBack, PanelToggle } from "@garam/design/chat/panel.tsx";

import {
  BotProfilePanel,
  placeText,
  useBotProfile,
  type BotProfile,
} from "../../../../_components/bot-profile";
import {
  ChatFace,
  ChatWhose,
  type ReadAt,
} from "../../../../_components/chat-rows";
import { HeadBack } from "../../../../_components/head-back";
import { orgHref } from "../../../../_components/navigation";
import type { ShellChat } from "../../../../_components/org-shell";
import { useStatuses } from "../../../../_components/use-statuses";
import { ChatPanel, type PanelView } from "./chat-panel";
import { ChatStar } from "./chat-star";
import { SuggestionSetting } from "./suggestion-setting";

// Whether the panel stands open, held through one chat being left for
// another.
type Held = { open: () => boolean; keep: (open: boolean) => void };
const PanelHeld = createContext<Held | null>(null);

function heldPanel(): Held {
  let kept = false;
  return { open: () => kept, keep: (open) => void (kept = open) };
}

/** Keeps the panel open from one chat to the next beneath it. */
export function KeepPanel({ children }: { children: ReactNode }) {
  const [held] = useState(heldPanel);
  return <PanelHeld value={held}>{children}</PanelHeld>;
}

// The width a phone is, as `max-md` reads it.
const PHONE = "(max-width: 767px)";

/**
 * The open conversation: one line on who it is with, what was said, which
 * alone scrolls, and at the bottom where to write or why one cannot.
 * Where the other end is a bot, its name is a button that opens the
 * bot's profile beside the conversation and closes it again (garam
 * ADR-0365); the panel is the one Bots opens. A chat with a bot has a
 * button that opens the panel on what was made there (garam ADR-0422).
 */
export function ThreadFrame({
  org,
  grn,
  me,
  name,
  later,
  caption,
  profile,
  whose,
  said,
  read,
  suggest,
  foot,
  children,
}: {
  org: string;
  grn: string;
  /** The caller, under whom a star is kept; none where not known. */
  me: string | null;
  name: string;
  /**
   * What the list calls the chat where that is still being read; the
   * title says `name` until then, and where it answers null.
   */
  later?: Promise<string | null>;
  /** What the line under the name says where it is no bot's state. */
  caption: string | null;
  /** The bot's profile; none where the other end is not a bot. */
  profile: BotProfile | null;
  /** The chat as the list has it, with its organization and teams. */
  whose?: Pick<ShellChat, "org" | "orgName" | "teams" | "moreTeams">;
  /** The messages of a chat with a bot; none where the other end is none. */
  said?: readonly Said[];
  /** What the panel's times are read against. */
  read: ReadAt;
  /** Whether the caller has this chat suggest; none shows no setting. */
  suggest?: boolean;
  /** What stands under the messages; none where they were not read. */
  foot?: React.ReactNode;
  children: React.ReactNode;
}) {
  const t = useTranslator();
  const panel = useBotProfile();
  const shown = profile !== null && panel.grn === profile.grn;
  const statusOf = useStatuses([org]);
  const held = useContext(PanelHeld);
  // Another chat finds an open panel at its first view.
  const [view, setView] = useState<PanelView | undefined>(() =>
    held?.open() && said ? { view: "chat" } : undefined,
  );
  const open = shown || view !== undefined;
  useEffect(() => {
    if (said) held?.keep(open);
  });
  const toggle = useRef<HTMLButtonElement>(null);
  // A phone's panel is the whole screen, and the way back leaves it
  // before it leaves the chat: opening it adds a step to go back from.
  const stepped = useRef(false);
  const step = () => {
    if (stepped.current || !window.matchMedia?.(PHONE).matches) return;
    window.history.pushState({ panel: true }, "");
    stepped.current = true;
  };
  // Back from a page the panel led to lands on the step opening it added:
  // the panel stands again, so the next way back closes it rather than
  // doing nothing.
  const inChat = said !== undefined;
  useEffect(() => {
    if (!inChat || !window.history.state?.panel) return;
    stepped.current = true;
    queueMicrotask(() => setView({ view: "chat" }));
  }, [inChat]);
  const closeAll = () => {
    setView(undefined);
    if (shown) panel.close();
    else toggle.current?.focus();
    if (stepped.current) {
      stepped.current = false;
      window.history.back();
    }
  };
  useEffect(() => {
    const back = () => {
      if (!stepped.current) return;
      stepped.current = false;
      setView(undefined);
      panel.close();
    };
    window.addEventListener("popstate", back);
    return () => window.removeEventListener("popstate", back);
  });
  const title = later ? (
    <Suspense fallback={name}>
      <LaterName later={later} name={name} />
    </Suspense>
  ) : (
    name
  );
  return (
    <div className="relative flex min-h-0 flex-1">
      <div className="flex min-w-0 flex-1 flex-col">
        <header className={chatHead}>
          <HeadBack
            label={t("chat.back")}
            href={orgHref(org, "chat")}
            className="-mr-2.5"
          />
          <span className={chatFace}>
            <ChatFace
              grn={grn}
              name={name}
              size={CHAT_FACE}
              status={statusOf(org, grn)}
            />
          </span>
          <div
            // Its padding is taken back, so the name starts where the
            // gap ends and what is hovered stands around it.
            className="relative -mx-2 flex min-w-0 flex-col gap-0.5 rounded-md px-2 has-[button:hover]:bg-accent max-md:min-h-11 max-md:justify-center"
          >
            <h1 className="flex min-w-0 text-name font-semibold">
              {profile ? (
                <button
                  type="button"
                  data-bot-opener={profile.grn}
                  aria-expanded={shown}
                  onClick={(event) => {
                    if (shown) return view ? panel.close() : closeAll();
                    step();
                    panel.open(profile.grn, event.currentTarget);
                  }}
                  // The whole block opens it, the state's line included.
                  className="flex min-w-0 outline-none after:absolute after:inset-0 after:rounded-md focus-visible:after:ring-3 focus-visible:after:ring-ring/50"
                >
                  <span className="truncate">{title}</span>
                </button>
              ) : (
                <span className="truncate">{title}</span>
              )}
            </h1>
            {whose ? (
              <p className="flex min-w-0 items-center gap-1 text-xs text-muted-foreground">
                <ChatWhose chat={whose} />
              </p>
            ) : profile ? (
              <p className="flex min-w-0 items-center gap-1 text-xs text-muted-foreground">
                <span className="truncate">
                  {placeText(profile.place, profile.placeName, t)}
                </span>
              </p>
            ) : (
              caption && (
                <p className="text-xs text-muted-foreground">{caption}</p>
              )
            )}
          </div>
          <div className="ml-auto flex items-center gap-2">
            {me && <ChatStar me={me} grn={grn} />}
            {said && (
              <PanelToggle
                ref={toggle}
                label={t("chatPanel.title")}
                open={open}
                onClick={() => {
                  if (open) return closeAll();
                  step();
                  setView({ view: "chat" });
                }}
              />
            )}
          </div>
        </header>
        {children}
        {foot && <div className={chatFoot}>{foot}</div>}
      </div>
      {shown ? (
        // Opened from the panel, the settings have a way back to it.
        <PanelBack.Provider
          value={
            view && { label: t("chatPanel.back"), back: () => panel.close() }
          }
        >
          <BotProfilePanel
            key={profile.grn}
            profile={profile}
            setting={
              suggest !== undefined && (
                <SuggestionSetting org={org} grn={grn} on={suggest} />
              )
            }
            onClose={closeAll}
            beside
          />
        </PanelBack.Provider>
      ) : (
        view &&
        said && (
          <ChatPanel
            org={org}
            grn={grn}
            name={name}
            view={view}
            show={setView}
            close={closeAll}
            said={said}
            read={read}
            openSettings={
              profile
                ? () => {
                    if (toggle.current) {
                      panel.open(profile.grn, toggle.current);
                    }
                  }
                : undefined
            }
          />
        )
      )}
    </div>
  );
}

function LaterName({
  later,
  name,
}: {
  later: Promise<string | null>;
  name: string;
}) {
  return use(later) ?? name;
}
