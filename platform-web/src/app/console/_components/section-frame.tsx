"use client";

import { UserRound } from "lucide-react";
import { usePathname } from "next/navigation";

import { Avatar, AvatarFallback } from "@garam/design/ui/avatar";
import { Separator } from "@garam/design/ui/separator";

import { IntentLink } from "./intent-link";
import {
  SESSIONS_LABEL,
  SETTINGS_ENTRY,
  navSection,
  orgHref,
  parseConsolePath,
  settingsLabel,
} from "./navigation";
import { useOrgShell } from "./org-shell";
import { OrgTile } from "./org-tile";

type SettingsLink = { label: string; href: string; current: boolean };

/** One group of Settings, told apart by its mark rather than a title. */
function SettingsGroup({
  label,
  mark,
  links,
}: {
  label: string;
  mark: React.ReactNode;
  links: readonly SettingsLink[];
}) {
  return (
    <div className="flex min-w-0 items-center gap-2 md:flex-col md:items-stretch md:gap-1">
      <div className="flex shrink-0 px-2">{mark}</div>
      <ul
        aria-label={label}
        className="flex min-w-0 gap-0.5 overflow-x-auto md:flex-col md:overflow-visible"
      >
        {links.map((link) => (
          <li key={link.href}>
            <IntentLink
              href={link.href}
              aria-current={link.current ? "page" : undefined}
              className="block rounded-md px-2 py-1.5 whitespace-nowrap text-muted-foreground outline-none hover:bg-accent hover:text-foreground focus-visible:ring-3 focus-visible:ring-ring/50 aria-[current=page]:bg-accent aria-[current=page]:text-foreground"
            >
              {link.label}
            </IntentLink>
          </li>
        ))}
      </ul>
    </div>
  );
}

/**
 * Which organization's settings these are. An organization whose name
 * was not read goes by its slug; the line keeps its height until the
 * layout has reported, so nothing below it moves.
 */
function SettingsLocation({ org }: { org: string }) {
  const shell = useOrgShell();
  return (
    <p className="min-h-4 self-end text-xs text-muted-foreground">
      {shell && `Organization · ${shell.name ?? org}`}
    </p>
  );
}

function SettingsNav({ org, current }: { org: string; current: string }) {
  // Read here rather than in the frame, so a report re-renders the
  // links alone and never the page beside them.
  const shell = useOrgShell();
  const hidden = new Set(shell?.hidden);
  return (
    <nav
      aria-label={SETTINGS_ENTRY.label}
      className="flex min-w-0 flex-col gap-3"
    >
      <SettingsGroup
        label="You"
        mark={
          <Avatar aria-hidden className="size-5">
            <AvatarFallback className="text-[0.625rem]">
              {shell?.user ? (
                shell.user.nickname.slice(0, 2).toUpperCase()
              ) : (
                <UserRound className="size-3.5" />
              )}
            </AvatarFallback>
          </Avatar>
        }
        links={[
          { label: SESSIONS_LABEL, href: "/console/sessions", current: false },
        ]}
      />
      <Separator />
      <SettingsGroup
        label="Organization"
        mark={<OrgTile name={shell?.name ?? org} size="sm" />}
        links={SETTINGS_ENTRY.sections
          .filter((segment) => !hidden.has(segment))
          .flatMap((segment) => navSection(segment) ?? [])
          .map((section) => ({
            label: settingsLabel(section),
            href: orgHref(org, section.segment),
            current: section.segment === current,
          }))}
      />
    </nav>
  );
}

/**
 * What stands around a section's own page (ADR-0224): the organization
 * named at the top right, and Settings' own navigation beside each of
 * its sections, the visitor's settings and then those of the
 * organization on screen. A page below a section,
 * such as an entry's or a create page, stands alone.
 */
export function SectionFrame({ children }: { children: React.ReactNode }) {
  const location = parseConsolePath(usePathname());
  if (
    location.kind !== "org" ||
    location.item !== undefined ||
    !SETTINGS_ENTRY.sections.includes(location.section.segment)
  ) {
    return children;
  }
  return (
    <div className="flex flex-col gap-2">
      <SettingsLocation org={location.org} />
      <div className="grid grid-cols-1 gap-6 md:grid-cols-[11rem_minmax(0,1fr)]">
        <SettingsNav org={location.org} current={location.section.segment} />
        <div className="flex min-w-0 flex-col gap-6">{children}</div>
      </div>
    </div>
  );
}
