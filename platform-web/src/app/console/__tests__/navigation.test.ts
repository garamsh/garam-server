import { describe, expect, it } from "vitest";

import {
  CONSOLE_SECTIONS,
  parseConsolePath,
} from "@/app/console/_components/navigation";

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
    expect(location.kind === "org" && location.section.label).toBe("nav.home");
  });

  it.each([
    "teams",
    "people",
    "agents",
    "projects",
    "connectors",
    "permissions",
    "audit",
  ])("reads the %s section", (segment) => {
    const location = parseConsolePath(`/console/orgs/acme/${segment}`);

    expect(location.kind === "org" && location.section.segment).toBe(segment);
  });

  it.each(["data", "data/0190f3a1"])(
    "places settings/%s in the settings",
    (below) => {
      const location = parseConsolePath(`/console/orgs/acme/settings/${below}`);

      expect(location.kind === "org" && location.section.segment).toBe(
        "settings",
      );
    },
  );

  it("reads an entry's page under a group, and nothing at the group itself", () => {
    expect(
      parseConsolePath("/console/orgs/acme/connectors/clusters/field-one"),
    ).toMatchObject({
      section: { segment: "connectors" },
      group: "clusters",
      item: "field-one",
    });
    // A group's list is on the section's own page.
    expect(parseConsolePath("/console/orgs/acme/connectors/clusters")).toEqual({
      kind: "unknown",
    });
    expect(
      parseConsolePath("/console/orgs/acme/connectors/elsewhere/x"),
    ).toEqual({ kind: "unknown" });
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

  it("places the add member form under Members", () => {
    expect(parseConsolePath("/console/orgs/acme/members/add")).toMatchObject({
      kind: "org",
      section: { segment: "members" },
      item: "add",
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

  it("reads the Store's pages and a maker's order below a product", () => {
    expect(parseConsolePath("/console/store")).toEqual({
      kind: "store",
      page: "browse",
    });
    expect(parseConsolePath("/console/store/products/p-1")).toEqual({
      kind: "store",
      page: "product",
    });
    expect(parseConsolePath("/console/store/orders")).toEqual({
      kind: "store",
      page: "orders",
    });
    expect(parseConsolePath("/console/store/orders/o-1")).toEqual({
      kind: "store",
      page: "order",
    });
    expect(parseConsolePath("/console/store/elsewhere")).toEqual({
      kind: "unknown",
    });
    expect(
      parseConsolePath("/console/orgs/acme/products/p-1/orders/o-1"),
    ).toMatchObject({ section: { segment: "products" }, item: "p-1" });
    expect(parseConsolePath("/console/orgs/acme/teams/eng/orders/o-1")).toEqual(
      { kind: "unknown" },
    );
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
    "/console/orgs/acme/audit/deeper",
    "/console/orgs/acme/teams/eng/deeper",
  ])("does not place %s", (pathname) => {
    expect(parseConsolePath(pathname)).toEqual({ kind: "unknown" });
  });
});

describe("the sections", () => {
  it("gate every section but Home on a read", () => {
    const ungated = CONSOLE_SECTIONS.filter(
      (section) => section.reads === undefined,
    ).map((section) => section.label);

    expect(ungated).toEqual(["nav.home"]);
  });
});

describe("an operator's setup page", () => {
  it("reads as a page of the operator, not as an identifier", () => {
    const location = parseConsolePath(
      "/console/orgs/acme/connectors/clusters/field-one/connect",
    );

    expect(location).toMatchObject({
      kind: "org",
      item: "field-one",
      itemPage: { segment: "connect" },
    });
  });

  it("reads a page no operator declares as unknown", () => {
    // Control: only the declared segment is a page of the operator.
    expect(
      parseConsolePath(
        "/console/orgs/acme/connectors/clusters/field-one/elsewhere",
      ),
    ).toEqual({ kind: "unknown" });
  });
});

describe("a mail domain's page", () => {
  it("reads as a page below Connectors, and nothing below it does", () => {
    const page = "/console/orgs/acme/connectors/mail-domains/d-1";

    expect(parseConsolePath(page)).toMatchObject({ kind: "org", item: "d-1" });
    expect(parseConsolePath(`${page}/deeper`)).toEqual({ kind: "unknown" });
  });
});

describe("a connection's page", () => {
  it("reads as a page below Connectors, and nothing below it does", () => {
    const page = "/console/orgs/acme/connectors/connections/slack";

    expect(parseConsolePath(page)).toMatchObject({
      group: "connections",
      item: "slack",
    });
    expect(parseConsolePath(`${page}/deeper`)).toEqual({ kind: "unknown" });
  });
});

describe("an installed app's instance page", () => {
  it("reads as an instance of the installation, not as a page of it", () => {
    const location = parseConsolePath(
      "/console/orgs/acme/connectors/services/garam-bot-connector/i-1a2b",
    );

    expect(location).toMatchObject({
      kind: "org",
      item: "garam-bot-connector",
      child: "i-1a2b",
    });
  });

  it("reads an instance's page deeper than that as unknown", () => {
    // Control: only the section's declared depth is a page.
    expect(
      parseConsolePath(
        "/console/orgs/acme/connectors/services/garam-bot-connector/i-1a2b/x",
      ),
    ).toEqual({ kind: "unknown" });
  });

  it("does not read a third segment of a section that has no instances", () => {
    expect(parseConsolePath("/console/orgs/acme/teams/core/members")).toEqual({
      kind: "unknown",
    });
  });
});
