import { axeViolations, expectHydrated, useTheme } from "./axe";
import { makePage, readPage, readSharing } from "./cowork";
import { expect, holdSession, test } from "./fixtures";
import { seedMember } from "./seed";

for (const theme of ["light", "dark"] as const) {
  test.describe(`Cowork in the ${theme} theme`, () => {
    test.beforeEach(async ({ page }) => {
      await useTheme(page, theme);
    });

    test("writes a new page, and it is there on the next visit", async ({
      page,
      signedIn,
    }) => {
      await page.goto(`/console/orgs/${signedIn.orgSlug}/cowork`);
      await expectHydrated(page);
      await expect(page.locator("html")).toHaveClass(
        theme === "dark" ? /\bdark\b/ : /^(?!.*\bdark\b)/,
      );
      // A wide screen makes a page from the entered menu (ADR-0423).
      await page
        .getByRole("button", { name: "Make", exact: true })
        .first()
        .click();
      await page
        .getByRole("menuitem", { name: "New page", exact: true })
        .click();
      await expect(page).toHaveURL(
        new RegExp(`/console/orgs/${signedIn.orgSlug}/cowork/.+`),
      );
      const id = new URL(page.url()).pathname.split("/").at(-1)!;

      await page.getByRole("textbox", { name: "Title" }).click();
      await page.keyboard.type("Launch plan");
      await page.getByRole("textbox", { name: "Text" }).first().click();
      await page.keyboard.type("Ship it on Monday");

      await expect
        .poll(async () => {
          const kept = await readPage(signedIn, id);
          return [kept.title, kept.body];
        })
        .toEqual(["Launch plan", "Ship it on Monday"]);
      await page.reload();
      await expect(page.getByRole("textbox", { name: "Title" })).toHaveText(
        "Launch plan",
      );
      await expect(page.getByText("Ship it on Monday")).toBeVisible();
    });

    test("shares a page with a member to view, who reads it and cannot change it", async ({
      page,
      context,
      baseURL,
      signedIn,
    }) => {
      const member = await seedMember(signedIn);
      const made = await makePage(signedIn, {
        title: "Launch plan",
        body: "Ship it on Monday",
      });
      const address = `/console/orgs/${signedIn.orgSlug}/cowork/${made.id}`;
      await page.goto(address);
      await expectHydrated(page);

      await page.getByRole("button", { name: /^Share/ }).click();
      const dialog = page.getByRole("dialog", { name: "Share “Launch plan”" });
      await dialog
        .getByRole("checkbox", { name: /^Only those listed/ })
        .check();
      await dialog
        .getByRole("textbox", { name: "Add people, bots or teams" })
        .fill(member.nickname);
      await dialog.getByRole("button", { name: member.nickname }).click();
      const row = dialog
        .getByRole("listitem")
        .filter({ hasText: member.nickname });
      await row.getByRole("button", { name: "Edit" }).click();
      // The save answers once the server enforces the new role, which
      // the list read below holds before then.
      const enforced = page.waitForResponse((response) =>
        (response.request().postData() ?? "").includes('"role":"view"'),
      );
      await page.getByRole("menuitem", { name: "View" }).click();
      await enforced;
      await expect(row.getByRole("button", { name: "View" })).toBeVisible();
      expect(await axeViolations(page, ['[role="dialog"]'])).toEqual([]);
      await expect
        .poll(async () =>
          (await readSharing(signedIn, made.id)).shares.map((s) => s.role),
        )
        .toContain("view");

      await context.clearCookies();
      await holdSession(context, baseURL, member.sessionToken);
      await page.goto(address);
      await expectHydrated(page);
      await expect(page.getByText("Ship it on Monday")).toBeVisible();
      await expect(
        page.getByRole("textbox", { name: "Title" }),
      ).toHaveAttribute("aria-readonly", "true");
    });

    test("views a page, its lines and the tree it is in", async ({
      page,
      signedIn,
    }) => {
      const made = await makePage(signedIn, {
        title: "Launch plan",
        body: "# Steps\nShip it on Monday",
      });
      await page.goto(`/console/orgs/${signedIn.orgSlug}/cowork/${made.id}`);
      await expectHydrated(page);

      await expect(page.getByRole("textbox", { name: "Title" })).toHaveText(
        "Launch plan",
      );
      await expect(page.getByText("Ship it on Monday")).toBeVisible();
      await expect(
        page.getByRole("tree").getByText("Launch plan"),
      ).toBeVisible();
      expect(await axeViolations(page)).toEqual([]);
    });
  });
}
