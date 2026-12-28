"use client";

import { ArrowLeft, Check, ChevronsUpDown } from "lucide-react";

import { Rows } from "@garam/design/components/rows-loading";
import { cn } from "@garam/design/lib/class-names";
import { orgColor, orgInitial } from "@garam/design/lib/org-color";
import { walkRows } from "@garam/design/menu/entry.tsx";
import {
  type OrganizationKey,
  SECTION_ICONS,
  SECTION_WORDS,
} from "@garam/design/settings/sections.ts";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@garam/design/ui/dropdown-menu";

import { useTranslator } from "@/lib/messages/locale-context";

import { BrandMark } from "./console-mark";
import { IntentLink } from "./intent-link";
import type { ConsoleOrg } from "./navigation";
import { mayAdminister } from "./shell-menu";
import { rememberChosen } from "./org-shell";
import { CONSOLE_GROUPS, settingsHref } from "./settings/nav";

const ROW =
  "flex h-8.5 w-full items-center gap-2.5 rounded-md px-3 text-sm text-sidebar-foreground outline-none transition-colors duration-150 hover:bg-sidebar-accent focus-visible:ring-2 focus-visible:ring-sidebar-ring max-md:h-11 aria-[current=page]:bg-sidebar-accent aria-[current=page]:font-semibold aria-[current=page]:text-sidebar-accent-foreground";

function Badge({ org }: { org: ConsoleOrg }) {
  return (
    <span
      aria-hidden
      className={cn(
        "flex size-6 shrink-0 items-center justify-center rounded-md text-xs leading-none",
        orgColor(org.slug),
      )}
    >
      {orgInitial(org.name)}
    </span>
  );
}

/**
 * The menu of the garam console: the organization managed, its screens,
 * and the way back to the app. It takes the column's place on each of
 * those screens, so an address opened directly draws it too.
 */
export function ConsoleMenu({
  org,
  orgs,
  current,
  screens,
  reading,
  back,
  account,
  onNavigate,
}: {
  org: string;
  orgs: readonly ConsoleOrg[];
  current: OrganizationKey;
  /** The screens the person manages here. */
  screens: readonly OrganizationKey[];
  /** Which screens garam denies is still being read. */
  reading: boolean;
  back: string;
  account: React.ReactNode;
  onNavigate?: () => void;
}) {
  const t = useTranslator();
  const here = orgs.find((one) => one.slug === org) ?? {
    slug: org,
    name: org,
  };
  // The organizations the person manages; a role not said is offered.
  const managed = orgs.filter(
    (one) => one.role === undefined || mayAdminister(one.role),
  );
  const groups = CONSOLE_GROUPS.map((group) =>
    group.filter((key) => screens.includes(key)),
  ).filter((group) => group.length > 0);
  return (
    <div className="flex h-full min-h-0 flex-col">
      <p className="mx-2 mt-2 flex h-10 max-md:mt-4 shrink-0 items-center gap-2.5 px-2 text-name font-semibold text-sidebar-accent-foreground">
        <BrandMark className="size-6.5 shrink-0" />
        <span className="truncate">{t("shell.console")}</span>
      </p>
      <div className="px-2 pt-2.5 max-md:pt-3.5">
        <DropdownMenu>
          <DropdownMenuTrigger
            aria-label={t("shell.switchOrg", { name: here.name })}
            className="flex h-10.5 max-md:h-12 w-full min-w-0 items-center gap-2.5 rounded-lg border border-sidebar-border bg-background px-2.5 transition-colors outline-none hover:bg-sidebar-accent focus-visible:ring-2 focus-visible:ring-sidebar-ring data-[state=open]:border-input"
          >
            <Badge org={here} />
            <span className="min-w-0 flex-1 truncate text-left text-sm font-semibold text-foreground">
              {here.name}
            </span>
            <ChevronsUpDown
              aria-hidden
              className="size-3.5 shrink-0 text-muted-foreground"
            />
          </DropdownMenuTrigger>
          <DropdownMenuContent
            align="start"
            collisionPadding={8}
            className="w-(--radix-dropdown-menu-trigger-width) p-1.5"
          >
            {managed.map((one) => (
              <DropdownMenuItem
                key={one.slug}
                asChild
                className="h-9 w-full gap-2 px-2 aria-[current]:bg-accent max-md:h-11"
              >
                <IntentLink
                  href={settingsHref("members", one.slug)}
                  onClick={() => {
                    rememberChosen(one.slug);
                    onNavigate?.();
                  }}
                  aria-current={one.slug === org ? "true" : undefined}
                >
                  <Badge org={one} />
                  <span className="min-w-0 flex-1 truncate text-left">
                    {one.name}
                  </span>
                  {one.slug === org && <Check aria-hidden className="size-4" />}
                </IntentLink>
              </DropdownMenuItem>
            ))}
          </DropdownMenuContent>
        </DropdownMenu>
      </div>
      <nav
        aria-label={t("shell.console")}
        className="min-h-0 flex-1 overflow-y-auto px-2 pt-3.5 pb-2"
      >
        {reading ? (
          <Rows label={t("prefs.reading")} rows={7} avatar={false} />
        ) : (
          groups.map((group, at) => (
            <div key={group[0]}>
              {at > 0 && <div aria-hidden className="mx-3 my-2.5 border-t" />}
              <ul className="flex flex-col gap-px">
                {group.map((key) => {
                  const Icon = SECTION_ICONS[key];
                  return (
                    <li key={key}>
                      <IntentLink
                        href={settingsHref(key, org)}
                        onClick={onNavigate}
                        data-row
                        onKeyDown={walkRows}
                        aria-current={key === current ? "page" : undefined}
                        className={ROW}
                      >
                        <Icon
                          aria-hidden
                          className="size-4 shrink-0 text-muted-foreground"
                        />
                        <span className="truncate">
                          {t(SECTION_WORDS[key])}
                        </span>
                      </IntentLink>
                    </li>
                  );
                })}
              </ul>
            </div>
          ))
        )}
      </nav>
      <div className="px-2 pb-px">
        <IntentLink href={back} onClick={onNavigate} data-back className={ROW}>
          <ArrowLeft
            aria-hidden
            className="size-4 shrink-0 text-muted-foreground"
          />
          <span className="truncate">{t("shell.backToApp")}</span>
        </IntentLink>
      </div>
      <div className="border-t border-sidebar-border px-2 pt-1.5 pb-2 max-md:py-0.5">
        {account}
      </div>
    </div>
  );
}
