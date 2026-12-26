import {
  ORGANIZATION,
  type OrganizationKey,
  type SettingsKey,
} from "@garam/design/settings/sections.ts";

import {
  MY_SCREENS,
  orgHref,
  type ConsoleLocation,
  type MyScreen,
} from "../navigation";
import type { OrgRole } from "../org-role";
import { mayAdminister } from "../shell-menu";

/** The section of an organization each of its settings is drawn at. */
const SECTION: Record<OrganizationKey, string> = {
  general: "settings",
  products: "products",
  members: "members",
  permissions: "permissions",
  access: "audit",
  skills: "skills",
  "org-connectors": "connectors",
};

/** The section an organization's screen is drawn at. */
export const organizationSection = (key: OrganizationKey): string =>
  SECTION[key];

/** The sections reached from a settings screen, which mark its row. */
const BELOW: Readonly<Record<string, OrganizationKey>> = {
  "registered-bots": "members",
  projects: "permissions",
};

/** The screen of the settings a location shows, where it shows one. */
export function settingsKeyOf(
  location: ConsoleLocation,
): SettingsKey | undefined {
  if (location.kind === "settings") return location.page;
  if (location.kind !== "org") return undefined;
  const { segment } = location.section;
  return ORGANIZATION.find((key) => SECTION[key] === segment) ?? BELOW[segment];
}

const isMine = (key: SettingsKey): key is MyScreen =>
  (MY_SCREENS as readonly string[]).includes(key);

/** Where a screen of the settings is; `org` is the chosen organization. */
export function settingsHref(key: SettingsKey, org: string | null): string {
  if (isMine(key)) return `/console/settings/${key}`;
  return org === null
    ? "/console/orgs"
    : orgHref(org, SECTION[key as OrganizationKey]);
}

/**
 * The organization's screens for the person's role in it: its products
 * alone for a member. A role that could not be read hides none, since
 * garam refuses what the person may not do. A screen whose section garam
 * denies them has no row.
 */
export function organizationScreens(
  role: OrgRole | null,
  hidden: ReadonlySet<string>,
): readonly OrganizationKey[] {
  const offered =
    role !== null && !mayAdminister(role)
      ? (["products"] as const)
      : ORGANIZATION;
  return offered.filter((key) => !hidden.has(SECTION[key]));
}
