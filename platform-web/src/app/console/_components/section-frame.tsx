"use client";

import { usePathname } from "next/navigation";

import { cn } from "@garam/design/lib/utils";

import { IntentLink } from "./intent-link";
import {
  SETTINGS_ENTRY,
  navSection,
  orgHref,
  parseConsolePath,
  settingsLabel,
  type ConsoleSection,
} from "./navigation";
import { useOrgShell } from "./org-shell";

/** The sections listed as tabs of one "People & teams" page. */
const PEOPLE_TABS = ["people", "teams"];

function SectionLinks({
  label,
  org,
  current,
  sections,
  nameOf,
  className,
}: {
  label: string;
  org: string;
  current: ConsoleSection;
  sections: readonly string[];
  nameOf: (section: ConsoleSection) => string;
  className: string;
}) {
  // Read here rather than in the frame, so a report re-renders the
  // links alone and never the page beside them.
  const hidden = new Set(useOrgShell()?.hidden);
  return (
    <nav aria-label={label}>
      <ul className={cn("flex gap-0.5 overflow-x-auto", className)}>
        {sections
          .filter((segment) => !hidden.has(segment))
          .flatMap((segment) => navSection(segment) ?? [])
          .map((section) => (
            <li key={section.segment}>
              <IntentLink
                href={orgHref(org, section.segment)}
                aria-current={section === current ? "page" : undefined}
                className="block rounded-md px-2 py-1.5 whitespace-nowrap text-muted-foreground outline-none hover:bg-accent hover:text-foreground focus-visible:ring-3 focus-visible:ring-ring/50 aria-[current=page]:bg-accent aria-[current=page]:text-foreground"
              >
                {nameOf(section)}
              </IntentLink>
            </li>
          ))}
      </ul>
    </nav>
  );
}

/**
 * What stands around a section's own page (ADR-0204): Organization
 * settings' navigation beside each of its sections, and the People and
 * Teams tabs under one title above those two. A page below a section, such as an
 * entry's or a create page, stands alone.
 */
export function SectionFrame({ children }: { children: React.ReactNode }) {
  const location = parseConsolePath(usePathname());
  if (location.kind !== "org" || location.item !== undefined) return children;
  const { org, section } = location;

  if (SETTINGS_ENTRY.sections.includes(section.segment)) {
    return (
      <div className="grid grid-cols-1 gap-6 md:grid-cols-[11rem_minmax(0,1fr)]">
        <SectionLinks
          label={SETTINGS_ENTRY.label}
          org={org}
          current={section}
          sections={SETTINGS_ENTRY.sections}
          nameOf={settingsLabel}
          className="md:flex-col md:overflow-visible"
        />
        <div className="flex min-w-0 flex-col gap-6">{children}</div>
      </div>
    );
  }
  if (PEOPLE_TABS.includes(section.segment)) {
    return (
      <div className="flex flex-col gap-6">
        <div className="flex flex-col gap-3">
          <h1 className="text-2xl tracking-tight">People &amp; teams</h1>
          <SectionLinks
            label="People & teams"
            org={org}
            current={section}
            sections={PEOPLE_TABS}
            nameOf={(tab) => tab.label}
            className="border-b pb-2"
          />
        </div>
        {children}
      </div>
    );
  }
  return children;
}
