"use client";

import { KeyRound, LogOut, Store, UserRound } from "lucide-react";

import { Avatar, AvatarFallback } from "@garam/design/ui/avatar";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@garam/design/ui/dropdown-menu";
import { logOut } from "@/features/auth/actions";
import { dropUnsent } from "@/features/orgs/actions";
import { initials } from "@/lib/initials";
import { useTranslator } from "@/lib/messages/locale-context";

import { dropPorts } from "./cowork/ports";
import { IntentLink } from "./intent-link";
import { sendWaitingActs } from "./undo-toast";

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
          <Avatar className={withName ? "size-6" : "size-8"}>
            <AvatarFallback className="overflow-hidden text-caption leading-none whitespace-nowrap">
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
          <IntentLink href="/console/settings/profile">
            <KeyRound />
            {t("shell.sessions")}
          </IntentLink>
        </DropdownMenuItem>
        <DropdownMenuItem asChild>
          <IntentLink href="/console/store">
            <Store />
            {t("store.rail")}
          </IntentLink>
        </DropdownMenuItem>
        {/* What the person had not kept leaves with them. */}
        <form
          action={logOut}
          onSubmit={() => {
            sendWaitingActs();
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
