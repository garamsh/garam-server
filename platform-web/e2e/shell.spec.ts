import { expect, test } from "./fixtures";

// The console shell around pages that are not there, and the focus ring
// it gives everything a keyboard can reach.
test.describe("console shell", () => {
  test("keeps the organization around an entry that is not there", async ({
    page,
    signedIn,
  }) => {
    await page.goto(`/console/orgs/${signedIn.orgSlug}/teams/no-such-team`);

    await expect(
      page.getByRole("heading", { level: 1, name: "Page not found" }),
    ).toBeVisible();
    // The sidebar still names the organization the page is inside and
    // holds the part of the menu the page belongs to unfolded: its list
    // is on screen, and it offers no button to fold it, since the entry
    // that holds the page is always unfolded.
    await expect(
      page.getByRole("button", {
        name: `${signedIn.orgName}, switch organization`,
      }),
    ).toBeVisible();
    await expect(page.getByRole("list", { name: "Admin" })).toBeVisible();
    await expect(page.getByRole("button", { name: "Close Admin" })).toHaveCount(
      0,
    );
  });

  test("offers no sections inside an organization the caller does not hold", async ({
    page,
    signedIn,
  }) => {
    await page.goto(`/console/orgs/${signedIn.orgSlug}-absent`);

    await expect(
      page.getByRole("heading", { level: 1, name: "Page not found" }),
    ).toBeVisible();
    await expect(page.getByRole("list", { name: "Menu" })).toHaveCount(0);
  });

  test("draws one focus ring on a link in a page's content", async ({
    page,
    signedIn,
  }) => {
    await page.goto(`/console/orgs/${signedIn.orgSlug}/teams`);
    const link = page.getByRole("link", {
      name: signedIn.groupName,
      exact: true,
    });
    await expect(link).toBeVisible();

    // A key press first, so the browser treats the focus that follows
    // as keyboard focus and applies :focus-visible.
    await page.keyboard.press("Shift");
    await link.focus();
    await expect(link).toBeFocused();

    const style = await link.evaluate((element) => {
      const computed = getComputedStyle(element);
      return {
        visible: element.matches(":focus-visible"),
        outline: computed.outlineStyle,
        shadow: computed.boxShadow,
      };
    });
    // The state the assertion is about is the one the test set up.
    expect(style.visible).toBe(true);
    expect(style.outline).toBe("none");
    expect(style.shadow).not.toBe("none");
  });
});
