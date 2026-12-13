import { describe, expect, it } from "vitest";

import { CONSOLE_SECTIONS } from "@/app/console/_components/navigation";
import {
  SHELL_MENU,
  entryOf,
  flatItems,
  mayAdminister,
} from "@/app/console/_components/shell-menu";

describe("the organization's menu", () => {
  it("lists Cowork, Products, Bots, People and Admin in that order", () => {
    expect(
      SHELL_MENU.filter((entry) => !entry.unlisted).map((entry) => entry.id),
    ).toEqual(["cowork", "products", "bots", "people", "admin"]);
  });

  it("lists neither Chat nor Documents, whose columns still stand", () => {
    expect(
      SHELL_MENU.filter((entry) => entry.unlisted).map((entry) => entry.id),
    ).toEqual(["chat", "documents"]);
    expect(entryOf("chat")?.id).toBe("chat");
    expect(entryOf("documents")?.id).toBe("documents");
  });

  it("reaches every section but Home exactly once", () => {
    const listed = SHELL_MENU.flatMap((entry) =>
      flatItems(entry.items).map((item) => item.segment),
    );

    expect([...listed, ""].sort()).toEqual(
      CONSOLE_SECTIONS.map((section) => section.segment).sort(),
    );
  });

  it("opens each entry on a section it lists", () => {
    for (const entry of SHELL_MENU) {
      expect(flatItems(entry.items).map((item) => item.segment)).toContain(
        entry.home,
      );
    }
  });

  it("places a section under its entry and the landing page under none", () => {
    expect(entryOf("registered-bots")?.id).toBe("admin");
    expect(entryOf("audit")?.id).toBe("admin");
    expect(entryOf("overview")?.id).toBe("admin");
    expect(entryOf("members")?.id).toBe("admin");
    expect(entryOf("requests")?.id).toBe("admin");
    expect(entryOf("people")?.id).toBe("people");
    expect(entryOf("")).toBeUndefined();
    expect(entryOf("operators")).toBeUndefined();
  });

  it("shows Admin to owners and admins alone", () => {
    expect(mayAdminister("owner")).toBe(true);
    expect(mayAdminister("admin")).toBe(true);
    expect(mayAdminister("member")).toBe(false);
    expect(mayAdminister(null)).toBe(false);
  });
});
