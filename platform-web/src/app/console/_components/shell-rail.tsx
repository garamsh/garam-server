"use client";

import { Plus, Store, UserRound } from "lucide-react";
import Link from "next/link";
import { usePathname } from "next/navigation";

import { BrandMark } from "@garam/design/components/brand-mark";
import { cn } from "@garam/design/lib/utils";
import { useTranslator } from "@/lib/messages/locale-context";

import { parseConsolePath, type ConsoleOrg } from "./navigation";
import { IntentLink } from "./intent-link";
import { OrgTile } from "./org-tile";
import { PresenceBeat } from "./presence-beat";
import { ShellListSheet } from "./shell-list";
import { AppSettingsMenu, UserMenu } from "./user-menu";

/**
 * The 64px rail at the left edge (mockup 8, decision 2): the logo, one
 * badge per organization with the current one marked, the way to join
 * or create another, and at the foot the app's settings and the account. `orgs` is null when
 * the API did not answer; the organization on screen then has no badge
 * to mark, and the account and the theme stay reachable.
 */
export function ShellRail({
  orgs,
  nickname,
}: {
  orgs: readonly ConsoleOrg[] | null;
  nickname: string | null;
}) {
  const t = useTranslator();
  const location = parseConsolePath(usePathname());
  const active = location.kind === "org" ? location.org : null;

  return (
    <nav
      aria-label={t("shell.main")}
      className="sticky top-0 flex h-svh w-16 shrink-0 flex-col items-center gap-1 border-r bg-sidebar py-3"
    >
      <BrandMark
        linkComponent={IntentLink}
        wordmark="garam"
        className="gap-0 text-2xl [&>span]:sr-only"
      />
      <ShellListSheet orgs={orgs} />
      <ul
        aria-label={t("shell.spaces")}
        className="flex min-h-0 flex-col items-center gap-1 overflow-y-auto"
      >
        {orgs?.map((org) => {
          const current = org.slug === active;
          return (
            <li
              key={org.slug}
              className="relative flex h-[42px] w-16 justify-center"
            >
              <span
                aria-hidden
                className={cn(
                  "absolute top-1/2 left-0 w-1 -translate-y-1/2 rounded-r-full bg-foreground",
                  current ? "h-8" : "h-2 opacity-0",
                )}
              />
              <IntentLink
                href={`/console/orgs/${org.slug}`}
                aria-label={org.name}
                aria-current={current ? "page" : undefined}
                title={org.name}
                className={cn(
                  "flex rounded-xl outline-none focus-visible:ring-3 focus-visible:ring-ring/50",
                  current &&
                    "ring-2 ring-primary ring-offset-2 ring-offset-sidebar",
                )}
              >
                <OrgTile name={org.name} size="lg" />
              </IntentLink>
            </li>
          );
        })}
        <li>
          <IntentLink
            href="/console/orgs"
            aria-label={t("shell.addOrg")}
            title={t("shell.addOrg")}
            className="flex size-9 items-center justify-center rounded-xl border border-dashed text-muted-foreground outline-none hover:bg-sidebar-accent focus-visible:ring-3 focus-visible:ring-ring/50"
          >
            <Plus className="size-4" />
          </IntentLink>
        </li>
        <li>
          <Link
            href="/console/store"
            aria-label={t("store.rail")}
            aria-current={location.kind === "store" ? "page" : undefined}
            title={t("store.rail")}
            className={cn(
              "flex size-9 items-center justify-center rounded-xl text-muted-foreground outline-none hover:bg-sidebar-accent focus-visible:ring-3 focus-visible:ring-ring/50",
              location.kind === "store" && "bg-primary text-primary-foreground",
            )}
          >
            <Store className="size-4" />
          </Link>
        </li>
      </ul>
      <div className="mt-auto flex flex-col items-center gap-3">
        <AppSettingsMenu />
        <div className="relative">
          <UserMenu nickname={nickname} />
          {active !== null && <PresenceBeat org={active} />}
        </div>
      </div>
    </nav>
  );
}

/** The rail's frame while the organizations and the session are read. */
export function ShellRailFallback() {
  return (
    <div className="sticky top-0 flex h-svh w-16 shrink-0 flex-col items-center border-r bg-sidebar py-3">
      <UserRound
        className="mt-auto mb-2 size-5 text-muted-foreground"
        aria-hidden
      />
    </div>
  );
}
