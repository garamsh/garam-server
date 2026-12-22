import { describe, expect, it } from "vitest";

import { CONSOLE_SECTIONS } from "@/app/console/_components/navigation";
import {
  SHELL_MENU,
  entryOf,
  flatItems,
  mayAdminister,
} from "@/app/console/_components/shell-menu";

describe("the organization's menu", () => {
  it("lists the desktop's four first, then Products, People and Admin", () => {
    expect(SHELL_MENU.map((entry) => entry.id)).toEqual([
      "chat",
      "inbox",
      "cowork",
      "bots",
      "products",
      "people",
      "admin",
    ]);
    expect(
      SHELL_MENU.filter((entry) => entry.apart).map((entry) => entry.id),
    ).toEqual(["products"]);
  });

  it("opens Inbox on the mail, leaves Home to no entry, and lists Chat but no Documents", () => {
    expect(SHELL_MENU.find((entry) => entry.id === "inbox")?.home).toBe("mail");
    expect(entryOf("")).toBeUndefined();
    expect(entryOf("chat")?.id).toBe("chat");
    expect(entryOf("documents")).toBeUndefined();
  });

  it("reaches every section exactly once", () => {
    const listed = SHELL_MENU.flatMap((entry) =>
      flatItems(entry.items).map((item) => item.segment),
    );

    // Home, the organization's today, is opened from its name.
    expect([...listed].sort()).toEqual(
      CONSOLE_SECTIONS.map((section) => section.segment)
        .filter((segment) => segment !== "")
        .sort(),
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
    expect(entryOf("people")?.id).toBe("people");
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
