"use client";

import { MoreHorizontalIcon } from "lucide-react";
import { useState } from "react";

import { SettingsButton } from "@garam/design/settings/frame.tsx";
import {
  PROFILE_BUTTON,
  ProfileBlock,
  ProfileLine,
} from "@garam/design/settings/profile-parts.tsx";
import { cn } from "@garam/design/lib/class-names";
import { Button } from "@garam/design/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@garam/design/ui/dropdown-menu";
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from "@garam/design/ui/dialog";
import type { SignInKind, SignInWay } from "@/features/auth";
import { useLocale, useTranslator } from "@/lib/messages/locale-context";

import { useDay } from "../use-day";
import { WayIcon } from "../way-icon";
import { wayName } from "../way-name";
import { ChangePasswordForm } from "./change-password-form";

/** The ways a person can add, in the order they are offered. */
const ADDABLE: SignInKind[] = ["google", "apple", "email"];

/**
 * How the person signs in (garam ADR-0462). A way is proven on the host
 * one signs in on, so connecting and disconnecting open the site's page,
 * at `methods`, on that way. A `blocked` one offers nothing to press.
 */
export function SignInWays({
  ways,
  providers,
  methods,
  hasPassword,
  shown,
  app = null,
  blocked = false,
}: {
  ways: SignInWay[];
  providers: string[];
  methods: string;
  hasPassword: boolean;
  /**
   * The account the screen is drawn for, which the site's page and the
   * password form change no other than.
   */
  shown?: string;
  /** The account the app named, to come back with. */
  app?: string | null;
  blocked?: boolean;
}) {
  const t = useTranslator();
  const page = (change: "add" | "remove", kind: SignInKind) =>
    `${methods}?${new URLSearchParams({
      [change]: kind,
      ...(shown !== undefined && { shown }),
      ...(app !== null && { account: app }),
    })}`;
  const more = ADDABLE.filter(
    (kind) =>
      providers.includes(kind) && !ways.some((way) => way.kind === kind),
  );
  return (
    <ProfileBlock id="sign-in-methods" title={t("shell.ways.title")}>
      {ways.map((way) => (
        <ProfileLine
          key={way.kind}
          mark={<WayIcon kind={way.kind} />}
          name={t(
            way.kind === "email" && hasPassword
              ? "console.ways.emailPassword"
              : (wayName(way.kind) ?? "shell.ways.other"),
          )}
          detail={<AddedOn at={way.addedAt} />}
        >
          <WayButtons
            blocked={blocked}
            password={
              hasPassword && (way.kind === "email" || way.kind === "username")
            }
            // The last way stays.
            remove={ways.length > 1 ? page("remove", way.kind) : undefined}
            shown={shown}
          />
        </ProfileLine>
      ))}
      {more.map((kind) => (
        <ProfileLine
          key={kind}
          mark={<WayIcon kind={kind} />}
          name={t(wayName(kind) ?? "shell.ways.other")}
        >
          {blocked ? (
            <SettingsButton type="button" className={PROFILE_BUTTON} disabled>
              {t("console.ways.connect")}
            </SettingsButton>
          ) : (
            <SettingsButton className={PROFILE_BUTTON} asChild>
              <a href={page("add", kind)}>{t("console.ways.connect")}</a>
            </SettingsButton>
          )}
        </ProfileLine>
      ))}
    </ProfileBlock>
  );
}

// What can be done to a way. A phone's line holds one button, so where
// there are two, disconnecting is in a menu there.
function WayButtons({
  password,
  remove,
  blocked,
  shown,
}: {
  password: boolean;
  remove?: string;
  shown?: string;
  blocked: boolean;
}) {
  const t = useTranslator();
  if (blocked) {
    return (
      <>
        {password && (
          <SettingsButton type="button" className={PROFILE_BUTTON} disabled>
            {t("console.password.title")}
          </SettingsButton>
        )}
        {remove && (
          <SettingsButton
            type="button"
            className={cn(PROFILE_BUTTON, password && "max-md:hidden")}
            disabled
          >
            {t("console.ways.disconnect")}
          </SettingsButton>
        )}
      </>
    );
  }
  return (
    <>
      {password && <ChangePassword shown={shown} />}
      {remove && (
        <SettingsButton
          className={cn(PROFILE_BUTTON, password && "max-md:hidden")}
          asChild
        >
          <a href={remove}>{t("console.ways.disconnect")}</a>
        </SettingsButton>
      )}
      {password && remove && (
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button
              variant="ghost"
              size="icon-lg"
              className="md:hidden"
              aria-label={t("console.ways.more")}
            >
              <MoreHorizontalIcon />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            <DropdownMenuItem asChild>
              <a href={remove}>{t("console.ways.disconnect")}</a>
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      )}
    </>
  );
}

function AddedOn({ at }: { at: string }) {
  const t = useTranslator();
  const date = useDay(at, useLocale());
  return t("console.ways.addedOn", { date });
}

function ChangePassword({ shown }: { shown?: string }) {
  const t = useTranslator();
  const [open, setOpen] = useState(false);
  return (
    <>
      <SettingsButton
        type="button"
        className={PROFILE_BUTTON}
        onClick={() => setOpen(true)}
      >
        {t("console.password.title")}
      </SettingsButton>
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent aria-describedby={undefined}>
          <DialogHeader>
            <DialogTitle>{t("console.password.title")}</DialogTitle>
          </DialogHeader>
          <ChangePasswordForm shown={shown} />
        </DialogContent>
      </Dialog>
    </>
  );
}
