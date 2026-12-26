import { describe, expect, it } from "vitest";

import { CONSOLE_SECTIONS } from "@/app/console/_components/navigation";
import {
  organizationScreens,
  settingsKeyOf,
} from "@/app/console/_components/settings/nav";
import {
  MY_MENU,
  ORG_MENU,
  SHELL_MENU,
  entryOf,
  flatItems,
  mayAdminister,
  shownItems,
} from "@/app/console/_components/shell-menu";

describe("the organization's menu", () => {
  it("lists the person's own entries above the organization's", () => {
    expect(MY_MENU.map((entry) => entry.id)).toEqual([
      "chat",
      "inbox",
      "bots",
      "documents",
      "skills",
    ]);
    expect(ORG_MENU.map((entry) => entry.id)).toEqual(["teams", "cowork"]);
  });

  it("opens My bots and My documents on pages of no organization", () => {
    expect(MY_MENU.map((entry) => entry.href)).toEqual([
      undefined,
      undefined,
      "/console/bots",
      "/console/documents",
      "/console/skills",
    ]);
  });

  it("leaves Home to no entry", () => {
    expect(entryOf("")).toBeUndefined();
    expect(entryOf("chat")?.id).toBe("chat");
    expect(entryOf("mail")?.id).toBe("inbox");
    expect(entryOf("documents")).toBeUndefined();
  });

  it("reaches no section twice", () => {
    const listed = SHELL_MENU.flatMap((entry) =>
      shownItems(entry, new Set()).map((item) => item.segment),
    );
    expect(new Set(listed).size).toBe(listed.length);
  });

  it("reaches every section here or in the settings", () => {
    const listed = SHELL_MENU.flatMap((entry) =>
      flatItems(entry.items).map((item) => item.segment),
    );
    const settings = CONSOLE_SECTIONS.map((section) => section.segment).filter(
      (segment) =>
        segment !== "" &&
        settingsKeyOf({
          kind: "org",
          org: "acme",
          section: CONSOLE_SECTIONS.find((each) => each.segment === segment)!,
        }) !== undefined,
    );

    // Home, the organization's today, is opened from its name.
    expect([...new Set([...listed, ...settings])].sort()).toEqual(
      CONSOLE_SECTIONS.map((section) => section.segment)
        .filter((segment) => segment !== "")
        .sort(),
    );
  });

  it("places a section under its entry and the landing page under none", () => {
    expect(entryOf("agents")?.id).toBe("teams");
    expect(entryOf("people")?.id).toBe("teams");
    expect(entryOf("")).toBeUndefined();
    expect(entryOf("members")).toBeUndefined();
    expect(entryOf("operators")).toBeUndefined();
  });

  it("shows a member Products alone of the settings, and an owner all of them", () => {
    expect(organizationScreens("member", new Set())).toEqual(["products"]);
    expect(organizationScreens("owner", new Set())).toEqual([
      "general",
      "products",
      "members",
      "permissions",
      "access",
      "skills",
      "org-connectors",
    ]);
    expect(organizationScreens("member", new Set(["products"]))).toEqual([]);
  });

  it("administers as owner or admin alone", () => {
    expect(mayAdminister("owner")).toBe(true);
    expect(mayAdminister("admin")).toBe(true);
    expect(mayAdminister("member")).toBe(false);
    expect(mayAdminister(null)).toBe(false);
  });
});
