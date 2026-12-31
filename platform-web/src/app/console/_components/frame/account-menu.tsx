"use client";

import { ChevronDown, UserRound } from "lucide-react";
import { useTransition } from "react";

import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@garam/design/ui/dropdown-menu";

import { logOut } from "@/features/auth/actions";
import { useTheme } from "@/hooks/use-theme";
import { setLocale } from "@/lib/set-locale";
import { useLocale, useTranslator } from "@/lib/messages/locale-context";
import { orElse } from "@/lib/unsent-action";

import { roleLabel, type OrgRole } from "../role-label";
import { signOut } from "../sign-out";

// Each language is named in itself.
const LANGUAGES = [
  { value: "en", name: "English" },
  { value: "ko", name: "한국어" },
] as const;

/**
 * The person, at the end of the console's bar: their role here, the
 * console's language and theme, and the way out.
 */
export function ConsoleAccount({
  nickname,
  role,
  org,
}: {
  nickname: string | null;
  role: OrgRole | null;
  /** The organization's name. */
  org: string;
}) {
  const t = useTranslator();
  const locale = useLocale();
  const { theme, setTheme } = useTheme();
  const [, start] = useTransition();
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        aria-label={t("shell.account")}
        data-console-tool="account"
      >
        <UserRound aria-hidden />
        <span>{nickname ?? t("shell.account")}</span>
        <ChevronDown aria-hidden />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" sideOffset={4} data-console-menu="">
        {nickname && (
          <>
            <DropdownMenuLabel data-console-who="">
              <b>{nickname}</b>
              {role && (
                <span>
                  {t("console.roleOf", { role: roleLabel(t, role), org })}
                </span>
              )}
            </DropdownMenuLabel>
            <DropdownMenuSeparator />
          </>
        )}
        <DropdownMenuLabel>{t("prefs.language")}</DropdownMenuLabel>
        <DropdownMenuRadioGroup
          value={locale}
          onValueChange={(value) =>
            start(() => orElse(setLocale(value), undefined))
          }
        >
          {LANGUAGES.map(({ value, name }) => (
            <DropdownMenuRadioItem key={value} value={value} lang={value}>
              {name}
            </DropdownMenuRadioItem>
          ))}
        </DropdownMenuRadioGroup>
        <DropdownMenuSeparator />
        <DropdownMenuLabel>{t("prefs.theme")}</DropdownMenuLabel>
        <DropdownMenuRadioGroup
          value={theme}
          onValueChange={(value) => setTheme(value as typeof theme)}
        >
          <DropdownMenuRadioItem value="system">
            {t("console.themeSystem")}
          </DropdownMenuRadioItem>
          <DropdownMenuRadioItem value="light">
            {t("prefs.themeLight")}
          </DropdownMenuRadioItem>
          <DropdownMenuRadioItem value="dark">
            {t("prefs.themeDark")}
          </DropdownMenuRadioItem>
        </DropdownMenuRadioGroup>
        <DropdownMenuSeparator />
        {/* The action signs out a page that has not taken up its script. */}
        <form
          action={logOut}
          onSubmit={(event) => {
            event.preventDefault();
            signOut();
          }}
        >
          <DropdownMenuItem asChild>
            <button type="submit" className="w-full">
              {t("shell.signOut")}
            </button>
          </DropdownMenuItem>
        </form>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
