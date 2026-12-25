import { describe, expect, it } from "vitest";

import { CONSOLE_SECTIONS } from "@/app/console/_components/navigation";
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
    ]);
    expect(ORG_MENU.map((entry) => entry.id)).toEqual([
      "teams",
      "cowork",
      "admin",
    ]);
  });

  it("opens My bots and My documents on pages of no organization", () => {
    expect(MY_MENU.map((entry) => entry.href)).toEqual([
      undefined,
      undefined,
      "/console/bots",
      "/console/documents",
    ]);
  });

  it("leaves Home to no entry", () => {
    expect(entryOf("")).toBeUndefined();
    expect(entryOf("chat")?.id).toBe("chat");
    expect(entryOf("mail")?.id).toBe("inbox");
    expect(entryOf("documents")).toBeUndefined();
  });

  it.each(["member", "owner"] as const)(
    "reaches no section twice as %s",
    (role) => {
      const listed = SHELL_MENU.flatMap((entry) =>
        shownItems(entry, role, new Set()).map((item) => item.segment),
      );
      expect(new Set(listed).size).toBe(listed.length);
    },
  );

  it("places the bots under Admin for an administrator, Teams otherwise", () => {
    expect(entryOf("agents", "owner")?.id).toBe("admin");
    expect(entryOf("agents", "member")?.id).toBe("teams");
    expect(entryOf("agents")?.id).toBe("teams");
  });

  it("reaches every section", () => {
    const listed = new Set(
      SHELL_MENU.flatMap((entry) =>
        flatItems(entry.items).map((item) => item.segment),
      ),
    );

    // Home, the organization's today, is opened from its name.
    expect([...listed].sort()).toEqual(
      CONSOLE_SECTIONS.map((section) => section.segment)
        .filter((segment) => segment !== "")
        .sort(),
    );
  });

  it("shows a member Products alone of Admin, and an owner all of it", () => {
    const admin = ORG_MENU.find((entry) => entry.id === "admin")!;
    expect(
      shownItems(admin, "member", new Set()).map((item) => item.segment),
    ).toEqual(["products"]);
    expect(shownItems(admin, "owner", new Set())).toHaveLength(
      admin.items.length,
    );
    expect(shownItems(admin, "member", new Set(["products"]))).toEqual([]);
  });

  it("places a section under its entry and the landing page under none", () => {
    expect(entryOf("registered-bots")?.id).toBe("admin");
    expect(entryOf("audit")?.id).toBe("admin");
    expect(entryOf("overview")?.id).toBe("admin");
    expect(entryOf("members")?.id).toBe("admin");
    expect(entryOf("people")?.id).toBe("teams");
    expect(entryOf("products")?.id).toBe("admin");
    expect(entryOf("")).toBeUndefined();
    expect(entryOf("operators")).toBeUndefined();
  });

  it("lists Admin as one level under four headings, with no row for a page that is a view of another", () => {
    const admin = SHELL_MENU.find((entry) => entry.id === "admin");
    expect(flatItems(admin?.items ?? [])).toHaveLength(
      admin?.items.length ?? -1,
    );
    expect(
      admin?.items.filter((item) => item.group).map((item) => item.group),
    ).toEqual([
      "shell.admin.groupPeople",
      "shell.admin.groupAccess",
      "shell.admin.groupRunning",
      "shell.admin.groupOrganization",
    ]);
    expect(
      Object.fromEntries(
        (admin?.items ?? [])
          .filter((item) => item.under)
          .map((item) => [item.segment, item.under]),
      ),
    ).toEqual({
      seats: "members",
      "registered-bots": "members",
      projects: "permissions",
    });
  });

  it("lists one Connectors row where Clusters, Apps and Connections were", () => {
    const admin = SHELL_MENU.find((entry) => entry.id === "admin");
    const running = flatItems(admin?.items ?? []).map((item) => item.segment);

    expect(running).toContain("connectors");
    for (const gone of ["clusters", "apps", "connections"]) {
      expect(running).not.toContain(gone);
    }
  });

  it("shows Admin to owners and admins alone", () => {
    expect(mayAdminister("owner")).toBe(true);
    expect(mayAdminister("admin")).toBe(true);
    expect(mayAdminister("member")).toBe(false);
    expect(mayAdminister(null)).toBe(false);
  });
});
