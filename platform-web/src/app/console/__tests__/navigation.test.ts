import { describe, expect, it } from "vitest";

import {
  CONSOLE_MENU,
  CONSOLE_SECTIONS,
  SETTINGS_ENTRY,
  consoleCrumbs,
  navSection,
  parseConsolePath,
} from "@/app/console/_components/navigation";

const orgs = [{ slug: "acme", name: "Acme" }];

describe("parseConsolePath", () => {
  it("reads the organizations list", () => {
    expect(parseConsolePath("/console/orgs")).toEqual({ kind: "orgs" });
  });

  it("reads the create form", () => {
    expect(parseConsolePath("/console/orgs/new")).toEqual({ kind: "new-org" });
  });

  it("reads an organization's Home", () => {
    const location = parseConsolePath("/console/orgs/acme");

    expect(location.kind).toBe("org");
    expect(location).toMatchObject({ org: "acme" });
    expect(location.kind === "org" && location.section.label).toBe("Home");
  });

  it.each([
    "teams",
    "people",
    "agents",
    "projects",
    "apps",
    "places",
    "consents",
    "permissions",
    "audit",
  ])("reads the %s section", (segment) => {
    const location = parseConsolePath(`/console/orgs/acme/${segment}`);

    expect(location.kind === "org" && location.section.segment).toBe(segment);
  });

  it("reads a team's own page, and the page that creates one", () => {
    expect(parseConsolePath("/console/orgs/acme/teams/eng")).toMatchObject({
      kind: "org",
      org: "acme",
      section: { segment: "teams" },
      item: "eng",
    });
    expect(parseConsolePath("/console/orgs/acme/teams/new")).toMatchObject({
      item: "new",
    });
  });

  it("reads a policy's page below Permissions", () => {
    expect(
      parseConsolePath("/console/orgs/acme/permissions/9f2ac1b4"),
    ).toMatchObject({
      section: { segment: "permissions" },
      item: "9f2ac1b4",
    });
  });

  it("reads an agent's page, and no retired template page below Agents", () => {
    expect(
      parseConsolePath("/console/orgs/acme/agents/9f2ac1b40d8e7a35"),
    ).toMatchObject({
      section: { segment: "agents" },
      item: "9f2ac1b40d8e7a35",
    });
    // garam's templates left the console (ADR-0116), so nothing sits
    // below `agents/templates`.
    expect(
      parseConsolePath("/console/orgs/acme/agents/templates/7c1e2a9b"),
    ).toEqual({ kind: "unknown" });
    // A section's entry has no pages below it, so the extra segment is
    // not read as a view's item.
    expect(parseConsolePath("/console/orgs/acme/teams/eng/members")).toEqual({
      kind: "unknown",
    });
  });

  it("reads an invitation", () => {
    expect(parseConsolePath("/console/invitations/token")).toEqual({
      kind: "invitation",
    });
  });

  it.each([
    "/login",
    "/console/orgs/acme/nothing",
    // The section's former address redirects before the shell reads it.
    "/console/orgs/acme/policies",
    // A section without item pages has nothing below it.
    "/console/orgs/acme/consents/deeper",
    "/console/orgs/acme/teams/eng/deeper",
  ])("does not place %s", (pathname) => {
    expect(parseConsolePath(pathname)).toEqual({ kind: "unknown" });
  });
});

describe("consoleCrumbs", () => {
  it("names the organization and the section", () => {
    const crumbs = consoleCrumbs(
      parseConsolePath("/console/orgs/acme/people"),
      orgs,
    );

    expect(crumbs).toEqual([
      { label: "Organizations", href: "/console/orgs" },
      { label: "Acme", href: "/console/orgs/acme" },
      { label: "Members" },
    ]);
  });

  it("links the section above a team and names the team", () => {
    const crumbs = consoleCrumbs(
      parseConsolePath("/console/orgs/acme/teams/eng"),
      orgs,
      "Engineering",
    );

    expect(crumbs).toEqual([
      { label: "Organizations", href: "/console/orgs" },
      { label: "Acme", href: "/console/orgs/acme" },
      { label: "Groups and leads", href: "/console/orgs/acme/teams" },
      { label: "Engineering" },
    ]);
  });

  it("calls a team page 'Team' until the page has named it", () => {
    const crumbs = consoleCrumbs(
      parseConsolePath("/console/orgs/acme/teams/eng"),
      orgs,
    );

    expect(crumbs.at(-1)).toEqual({ label: "Group" });
  });

  it("names the page that creates a team", () => {
    const crumbs = consoleCrumbs(
      parseConsolePath("/console/orgs/acme/teams/new"),
      orgs,
      "Engineering",
    );

    expect(crumbs.at(-1)).toEqual({ label: "New group" });
  });

  it("links Bots above a bot and names the page that creates one", () => {
    expect(
      consoleCrumbs(
        parseConsolePath("/console/orgs/acme/agents/9f2ac1b4"),
        orgs,
        "Scout",
      ).slice(2),
    ).toEqual([
      { label: "Bots", href: "/console/orgs/acme/agents" },
      { label: "Scout" },
    ]);
    expect(
      consoleCrumbs(parseConsolePath("/console/orgs/acme/agents/new"), orgs).at(
        -1,
      ),
    ).toEqual({ label: "New bot" });
  });

  it("names a policy's page", () => {
    const policy = parseConsolePath("/console/orgs/acme/permissions/9f2ac1b4");

    expect(consoleCrumbs(policy, orgs).at(-1)).toEqual({ label: "Policy" });
    expect(consoleCrumbs(policy, orgs, "Deny exports").at(-1)).toEqual({
      label: "Deny exports",
    });
  });

  it("names an operator's page, the identifier new included", () => {
    const operator = parseConsolePath("/console/orgs/acme/places/field-one");

    expect(consoleCrumbs(operator, orgs).at(-2)).toEqual({
      label: "Places",
      href: "/console/orgs/acme/places",
    });
    expect(consoleCrumbs(operator, orgs).at(-1)).toEqual({ label: "Cluster" });
    expect(consoleCrumbs(operator, orgs, "Field cluster").at(-1)).toEqual({
      label: "Field cluster",
    });
    // Operators has no create page: `new` is a valid identifier, so it
    // is an operator's page and takes the name that page reads.
    const named = parseConsolePath("/console/orgs/acme/places/new");
    expect(consoleCrumbs(named, orgs, "New cluster").at(-1)).toEqual({
      label: "New cluster",
    });
    // The control: a section with a create page still names it.
    expect(
      consoleCrumbs(
        parseConsolePath("/console/orgs/acme/teams/new"),
        orgs,
        "x",
      ).at(-1),
    ).toEqual({ label: "New group" });
  });

  it("falls back to the slug for an organization not in the list", () => {
    const crumbs = consoleCrumbs(parseConsolePath("/console/orgs/other"), []);

    expect(crumbs.map((crumb) => crumb.label)).toEqual([
      "Organizations",
      "other",
      "Home",
    ]);
  });

  it("names the CLI sign-in page and the sessions page, outside any organization", () => {
    expect(consoleCrumbs(parseConsolePath("/console/device"), orgs)).toEqual([
      { label: "Organizations", href: "/console/orgs" },
      { label: "Sign in the CLI" },
    ]);
    expect(consoleCrumbs(parseConsolePath("/console/sessions"), orgs)).toEqual([
      { label: "Organizations", href: "/console/orgs" },
      { label: "Sessions" },
    ]);
    // The control: nothing is placed below either.
    expect(parseConsolePath("/console/sessions/s-cli")).toEqual({
      kind: "unknown",
    });
  });

  it("names the invitation page (ADR-0011: it renders in the shell)", () => {
    const crumbs = consoleCrumbs(
      parseConsolePath("/console/invitations/token"),
      orgs,
    );

    expect(crumbs).toEqual([
      { label: "Organizations", href: "/console/orgs" },
      { label: "Invitation" },
    ]);
  });

  it("leaves the current page unlinked", () => {
    const crumbs = consoleCrumbs(parseConsolePath("/console/orgs"), orgs);

    expect(crumbs).toEqual([{ label: "Organizations" }]);
  });
});

describe("the sidebar's entries", () => {
  const sections = CONSOLE_MENU.filter((entry) => "sections" in entry);
  const entries = [...sections, SETTINGS_ENTRY];

  it("are Chat, Documents and Bots (ADR-0224)", () => {
    expect(CONSOLE_MENU.map((entry) => entry.label)).toEqual([
      "Chat",
      "Documents",
      "Bots",
    ]);
  });

  it("reach every section but Home exactly once (ADR-0224)", () => {
    const listed = entries.flatMap((entry) => entry.sections);

    // Home is reached through the organization switcher.
    expect([...listed, ""].sort()).toEqual(
      CONSOLE_SECTIONS.map((section) => section.segment).sort(),
    );
    expect(SETTINGS_ENTRY.sections).toEqual([
      "settings",
      "people",
      "teams",
      "projects",
      "permissions",
      "places",
      "apps",
      "consents",
      "audit",
    ]);
  });

  it("gates every section but Home on a read", () => {
    const ungated = CONSOLE_SECTIONS.filter(
      (section) => section.reads === undefined,
    ).map((section) => section.label);

    expect(ungated).toEqual(["Home"]);
  });

  it("resolves every entry to a section", () => {
    for (const entry of entries) {
      for (const segment of entry.sections) {
        expect(navSection(segment)).toBeDefined();
      }
    }
    // The control: a segment no section declares resolves to none.
    expect(navSection("operators")).toBeUndefined();
  });
});

describe("an operator's setup page", () => {
  it("reads as a page of the operator, not as an identifier", () => {
    const location = parseConsolePath(
      "/console/orgs/acme/places/field-one/connect",
    );

    expect(location).toMatchObject({
      kind: "org",
      item: "field-one",
      itemPage: { segment: "connect", label: "Connect" },
    });
  });

  it("links the operator above its setup and names both", () => {
    const crumbs = consoleCrumbs(
      parseConsolePath("/console/orgs/acme/places/field-one/connect"),
      orgs,
      "Field one",
    );

    expect(crumbs.slice(2)).toEqual([
      { label: "Places", href: "/console/orgs/acme/places" },
      { label: "Field one", href: "/console/orgs/acme/places/field-one" },
      { label: "Connect" },
    ]);
  });

  it("reads a page no operator declares as unknown", () => {
    // Control: only the declared segment is a page of the operator.
    expect(
      parseConsolePath("/console/orgs/acme/places/field-one/elsewhere"),
    ).toEqual({ kind: "unknown" });
  });
});

describe("an installed app's instance page", () => {
  it("reads as an instance of the installation, not as a page of it", () => {
    const location = parseConsolePath(
      "/console/orgs/acme/apps/garam-bot-connector/i-1a2b",
    );

    expect(location).toMatchObject({
      kind: "org",
      item: "garam-bot-connector",
      child: "i-1a2b",
    });
  });

  it("links the app above its instance and names all three", () => {
    const location = parseConsolePath(
      "/console/orgs/acme/apps/garam-bot-connector/i-1a2b",
    );

    // The page names the instance; the installation above it is the
    // app's slug, which is its name in the address.
    expect(consoleCrumbs(location, orgs, "Field one").slice(2)).toEqual([
      { label: "Apps", href: "/console/orgs/acme/apps" },
      {
        label: "garam-bot-connector",
        href: "/console/orgs/acme/apps/garam-bot-connector",
      },
      { label: "Field one" },
    ]);
    expect(consoleCrumbs(location, orgs).at(-1)).toEqual({
      label: "Instance",
    });
  });

  it("reads an instance's page deeper than that as unknown", () => {
    // Control: only the section's declared depth is a page.
    expect(
      parseConsolePath("/console/orgs/acme/apps/garam-bot-connector/i-1a2b/x"),
    ).toEqual({ kind: "unknown" });
  });

  it("does not read a third segment of a section that has no instances", () => {
    expect(parseConsolePath("/console/orgs/acme/teams/core/members")).toEqual({
      kind: "unknown",
    });
  });
});
