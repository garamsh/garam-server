"use client";

import { useEffect, useState, useTransition } from "react";
import {
  KeyRound,
  LogOut,
  Monitor,
  Moon,
  Settings,
  Share2,
  Sun,
  UserRound,
} from "lucide-react";

import { cn } from "@garam/design/lib/utils";
import { Avatar, AvatarFallback } from "@garam/design/ui/avatar";
import {
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@garam/design/ui/dropdown-menu";
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from "@garam/design/ui/tooltip";
import {
  logOut,
  readNotifications,
  setNotification,
  type NotificationKind,
  type NotificationsState,
} from "@/features/auth/actions";
import { dropUnsent } from "@/features/orgs/actions";
import { useTheme } from "@/hooks/use-theme";
import { LOCALES, LOCALE_SYSTEM, isLocale } from "@/lib/locale";
import { readLocaleChoice } from "@/lib/locale-client";
import { initials } from "@/lib/initials";
import { useTranslator } from "@/lib/messages/locale-context";
import { setLocale } from "@/lib/set-locale";
import { parseThemePreference } from "@garam/design/lib/theme";

import { dropPorts } from "./cowork/ports";
import { IntentLink } from "./intent-link";

const THEMES = [
  { value: "system", label: "shell.theme.system", icon: Monitor },
  { value: "light", label: "shell.theme.light", icon: Sun },
  { value: "dark", label: "shell.theme.dark", icon: Moon },
] as const;

const NOTIFICATIONS = [
  { kind: "chats", label: "shell.notifications.chats" },
  { kind: "handOffs", label: "shell.notifications.handOffs" },
  { kind: "faults", label: "shell.notifications.faults" },
] as const satisfies readonly { kind: NotificationKind; label: string }[];

/**
 * The member's notification choices, read from the platform each
 * time the menu opens and written back one kind at a time (ADR-0280).
 * What a checkbox shows is what the platform answered it holds.
 */
function NotificationChoices() {
  const t = useTranslator();
  const [state, setState] = useState<NotificationsState | null>(null);
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    let current = true;
    void readNotifications().then((read) => {
      if (current) setState(read);
    });
    return () => {
      current = false;
    };
  }, []);

  const choose = (kind: NotificationKind, on: boolean) => {
    void setNotification(kind, on).then((saved) => {
      setFailed(saved.status !== "ok");
      if (saved.status === "ok") setState(saved);
    });
  };

  return (
    <>
      <DropdownMenuLabel className="text-xs text-muted-foreground">
        {t("shell.notifications")}
      </DropdownMenuLabel>
      {state === null ? null : state.status === "unavailable" ? (
        <p role="status" className="px-2 py-1.5 text-sm text-muted-foreground">
          {t("shell.notifications.unavailable")}
        </p>
      ) : (
        NOTIFICATIONS.map(({ kind, label }) => (
          <DropdownMenuCheckboxItem
            key={kind}
            checked={state.notifications[kind]}
            onSelect={(event) => event.preventDefault()}
            onCheckedChange={(on) => choose(kind, on)}
          >
            {t(label)}
          </DropdownMenuCheckboxItem>
        ))
      )}
      {failed && (
        <p role="alert" className="px-2 py-1.5 text-sm text-destructive">
          {t("shell.notifications.saveFailed")}
        </p>
      )}
    </>
  );
}

/**
 * The console's language: the browser's own, until a person picks one.
 * Drawn only while the menu is open, so the cookie it reads is the
 * browser's and never a server render's.
 */
function LanguageChoices() {
  const t = useTranslator();
  const [, choose] = useTransition();
  const [chosen, setChosen] = useState(readLocaleChoice);
  return (
    <DropdownMenuRadioGroup
      value={chosen}
      onValueChange={(value) => {
        if (value !== LOCALE_SYSTEM && !isLocale(value)) return;
        setChosen(value);
        choose(() => setLocale(value));
      }}
    >
      <DropdownMenuRadioItem value={LOCALE_SYSTEM}>
        {t("locale.system")}
      </DropdownMenuRadioItem>
      {LOCALES.map((choice) => (
        <DropdownMenuRadioItem key={choice} value={choice}>
          {t(`locale.${choice}`)}
        </DropdownMenuRadioItem>
      ))}
    </DropdownMenuRadioGroup>
  );
}

/**
 * The app's own settings, the gear at the sidebar's foot (mockup 8,
 * decision 2): the console's theme and language, which belong to this
 * browser, and the member's notifications, which belong to them.
 */
export function AppSettingsMenu() {
  const t = useTranslator();
  const { theme, setTheme } = useTheme();

  return (
    <DropdownMenu>
      <TooltipProvider>
        <Tooltip>
          <TooltipTrigger asChild>
            <DropdownMenuTrigger asChild>
              <button
                type="button"
                aria-label={t("shell.settings")}
                className="flex size-7 items-center justify-center rounded-md text-muted-foreground outline-none max-md:size-11 transition-colors duration-150 hover:bg-sidebar-accent hover:text-foreground focus-visible:ring-3 focus-visible:ring-ring/50 data-[state=open]:bg-sidebar-accent"
              >
                <Settings className="size-4.25" />
              </button>
            </DropdownMenuTrigger>
          </TooltipTrigger>
          <TooltipContent side="top">{t("shell.settings")}</TooltipContent>
        </Tooltip>
      </TooltipProvider>
      <DropdownMenuContent
        className="min-w-56"
        align="end"
        side="top"
        sideOffset={8}
      >
        <DropdownMenuLabel className="text-xs text-muted-foreground">
          {t("shell.theme")}
        </DropdownMenuLabel>
        <DropdownMenuRadioGroup
          value={theme}
          onValueChange={(value) => setTheme(parseThemePreference(value))}
        >
          {THEMES.map(({ value, label, icon: Icon }) => (
            <DropdownMenuRadioItem key={value} value={value}>
              <Icon />
              {t(label)}
            </DropdownMenuRadioItem>
          ))}
        </DropdownMenuRadioGroup>
        <DropdownMenuSeparator />
        <DropdownMenuLabel className="text-xs text-muted-foreground">
          {t("locale.label")}
        </DropdownMenuLabel>
        <LanguageChoices />
        <DropdownMenuSeparator />
        <NotificationChoices />
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

/**
 * The signed-in identity and the way out. `nickname` is null when the
 * API did not say who is signed in; the sessions page and signing out
 * stay offered, since neither needs the answer.
 */
export function UserMenu({
  nickname,
  withName = false,
}: {
  nickname: string | null;
  /** Shows the nickname beside the avatar, as the sidebar's foot does. */
  withName?: boolean;
}) {
  const t = useTranslator();

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <button
          type="button"
          aria-label={t("shell.account")}
          title={nickname ?? t("shell.account")}
          className={
            withName
              ? "flex h-9 w-full min-w-0 items-center gap-2 rounded-md px-1.5 max-md:h-11 text-left text-sm outline-none transition-colors duration-150 hover:bg-sidebar-accent focus-visible:ring-3 focus-visible:ring-ring/50 data-[state=open]:bg-sidebar-accent"
              : "rounded-full outline-none focus-visible:ring-3 focus-visible:ring-ring/50"
          }
        >
          <Avatar className={withName ? "size-6.5" : "size-8"}>
            <AvatarFallback
              className={cn(
                "overflow-hidden text-caption leading-none whitespace-nowrap",
                withName && "border bg-background font-[650] text-foreground",
              )}
            >
              {nickname ? initials(nickname) : <UserRound className="size-4" />}
            </AvatarFallback>
          </Avatar>
          {withName && nickname && (
            <span className="min-w-0 flex-1 truncate">{nickname}</span>
          )}
        </button>
      </DropdownMenuTrigger>
      <DropdownMenuContent
        className="min-w-56"
        align={withName ? "start" : "end"}
        side={withName ? "top" : "right"}
        sideOffset={8}
      >
        <DropdownMenuItem asChild>
          <IntentLink href="/console/shared">
            <Share2 />
            {t("cowork.sharedWithMe")}
          </IntentLink>
        </DropdownMenuItem>
        <DropdownMenuItem asChild>
          <IntentLink href="/console/sessions">
            <KeyRound />
            {t("shell.sessions")}
          </IntentLink>
        </DropdownMenuItem>
        {/* What the person had not kept leaves with them. */}
        <form
          action={logOut}
          onSubmit={() => {
            dropPorts();
            dropUnsent();
          }}
        >
          <DropdownMenuItem asChild>
            <button type="submit" className="w-full">
              <LogOut />
              {t("shell.signOut")}
            </button>
          </DropdownMenuItem>
        </form>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
