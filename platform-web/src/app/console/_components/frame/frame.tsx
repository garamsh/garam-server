"use client";

import {
  Check,
  ChevronsUpDown,
  CircleQuestionMark,
  Menu,
  X,
} from "lucide-react";
import { useState } from "react";

import { Rows } from "@garam/design/components/rows-loading";
import { walkRows } from "@garam/design/menu/entry.tsx";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@garam/design/ui/dropdown-menu";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetTitle,
  SheetTrigger,
} from "@garam/design/ui/sheet";

import { useLocale, useTranslator } from "@/lib/messages/locale-context";

import { BrandMark } from "../console-mark";
import { IntentLink } from "../intent-link";
import { orgHref, type ConsoleOrg } from "../navigation";
import { roleIn } from "../org-role";
import { rememberChosen, useOrgShell } from "../org-shell";
import { PresenceBeat } from "../presence-beat";
import { mayAdminister } from "../shell-menu";
import { ConsoleAccount } from "./account-menu";
import { useConsoleScreen } from "./screen";
import { ConsoleSearch } from "./search";
import { CONSOLE_MENU, consoleRowOf } from "./sections";

/** The screen the frame is drawn around, or null where there is none. */
export const useConsoleFrame = useConsoleScreen;

function Lockup() {
  return (
    <span data-console-lockup="">
      <BrandMark />
      GARAM
    </span>
  );
}

/** The organization shown and the others the person manages. */
function OrgPicker({
  org,
  orgs,
  onNavigate,
}: {
  org: string;
  orgs: readonly ConsoleOrg[];
  onNavigate?: () => void;
}) {
  const t = useTranslator();
  const name = orgs.find((one) => one.slug === org)?.name ?? org;
  // A role not said is offered.
  const managed = orgs.filter(
    (one) => one.role === undefined || mayAdminister(one.role),
  );
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        aria-label={t("shell.switchOrg", { name })}
        data-console-org=""
      >
        <span>{name}</span>
        <ChevronsUpDown aria-hidden />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" sideOffset={4} data-console-menu="">
        {managed.map((one) => (
          <DropdownMenuItem key={one.slug} asChild>
            <IntentLink
              href={orgHref(one.slug, "members")}
              onClick={() => {
                rememberChosen(one.slug);
                onNavigate?.();
              }}
              aria-current={one.slug === org ? "true" : undefined}
            >
              <span>{one.name}</span>
              {one.slug === org && <Check aria-hidden />}
            </IntentLink>
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

/**
 * The site's help page in the console's language, in a tab of its own.
 * `site` is its English address.
 */
function HelpLink({ site }: { site: string }) {
  const t = useTranslator();
  const locale = useLocale();
  return (
    <a
      href={locale === "ko" ? `${site}/ko` : site}
      target="_blank"
      rel="noopener"
      data-console-help=""
    >
      <CircleQuestionMark aria-hidden />
      {t("console.help")}
    </a>
  );
}

/** The console's menu: words alone, under the name of each group. */
function SideMenu({
  org,
  segment,
  notice,
  onNavigate,
}: {
  org: string;
  segment: string;
  notice?: React.ReactNode;
  onNavigate?: () => void;
}) {
  const t = useTranslator();
  const shell = useOrgShell(org);
  const hidden = new Set(shell?.hidden);
  const current = consoleRowOf(segment);
  return (
    <>
      <nav aria-label={t("console.menu")} data-console-nav="">
        {/* A row is not drawn before it is known not to be denied. */}
        {shell === undefined ? (
          <Rows label={t("prefs.reading")} rows={7} avatar={false} />
        ) : (
          CONSOLE_MENU.map((group) => {
            const rows = group.rows.filter((row) => !hidden.has(row.segment));
            if (rows.length === 0) return null;
            return (
              <div key={group.title}>
                <h2>{t(group.title)}</h2>
                <ul aria-label={t(group.title)}>
                  {rows.map((row) => (
                    <li key={row.segment}>
                      <IntentLink
                        href={orgHref(org, row.segment)}
                        onClick={onNavigate}
                        data-row
                        onKeyDown={walkRows}
                        aria-current={row === current ? "page" : undefined}
                      >
                        {t(row.label)}
                      </IntentLink>
                    </li>
                  ))}
                </ul>
              </div>
            );
          })
        )}
      </nav>
      {notice}
    </>
  );
}

/**
 * The garam console's frame: a dark bar over the whole width, with the
 * company's mark, the organization, the search, the help page and the
 * account, and the menu beside the page. Below 768 pixels the menu,
 * with the organization at its head and the help page at its foot, is a
 * sheet the bar opens.
 */
export function ConsoleFrame({
  org,
  segment,
  orgs,
  nickname,
  notice,
  help,
}: {
  org: string;
  segment: string;
  orgs: readonly ConsoleOrg[];
  nickname: string | null;
  notice?: React.ReactNode;
  /** The help page's address, null where the site serves none. */
  help?: string | null;
}) {
  const t = useTranslator();
  const shell = useOrgShell(org);
  const [open, setOpen] = useState(false);
  const name = orgs.find((one) => one.slug === org)?.name ?? org;
  const close = () => setOpen(false);
  return (
    <>
      <header data-console-frame="" data-console-bar="">
        <Sheet open={open} onOpenChange={setOpen}>
          <SheetTrigger
            data-console-tool="menu"
            aria-label={t("console.menu.open")}
          >
            <Menu aria-hidden />
          </SheetTrigger>
          <SheetContent
            side="left"
            showCloseButton={false}
            data-console-drawer=""
          >
            <SheetTitle className="sr-only">{t("console.menu")}</SheetTitle>
            <SheetDescription className="sr-only">
              {t("console.menu")}
            </SheetDescription>
            <div data-console-drawer-head="">
              <Lockup />
              <button
                type="button"
                data-console-tool="close"
                aria-label={t("console.menu.close")}
                onClick={close}
              >
                <X aria-hidden />
              </button>
            </div>
            <OrgPicker org={org} orgs={orgs} onNavigate={close} />
            <SideMenu
              org={org}
              segment={segment}
              notice={notice}
              onNavigate={close}
            />
            {help && <HelpLink site={help} />}
          </SheetContent>
        </Sheet>
        <Lockup />
        <OrgPicker org={org} orgs={orgs} />
        <ConsoleSearch org={org} />
        <div data-console-end="">
          {help && <HelpLink site={help} />}
          <ConsoleAccount
            nickname={nickname}
            role={roleIn(shell?.role, orgs, org)}
            org={name}
          />
        </div>
      </header>
      <div data-console-side="">
        <SideMenu org={org} segment={segment} notice={notice} />
      </div>
      <PresenceBeat org={org} />
    </>
  );
}
