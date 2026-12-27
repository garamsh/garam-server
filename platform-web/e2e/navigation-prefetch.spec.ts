import { expect, test } from "./fixtures";

// Settings has no content links, so every prefetch belongs to the
// shell.
test.describe("console navigation prefetch", () => {
  test("prefetches a section only once the visitor points at it", async ({
    page,
    signedIn,
  }) => {
    const base = `/console/orgs/${signedIn.orgSlug}`;
    const prefetched: string[] = [];
    page.on("request", (request) => {
      if (request.headers()["next-router-prefetch"]) {
        prefetched.push(new URL(request.url()).pathname);
      }
    });

    await page.goto(`${base}/settings`);
    const sections = page.getByRole("list", { name: "Organization settings" });
    await expect(
      sections.getByRole("link", { name: "Permissions", exact: true }),
    ).toBeVisible();
    await page.waitForLoadState("networkidle");
    expect(
      prefetched,
      "no section or crumb is prefetched for being on screen",
    ).toEqual([]);

    await sections
      .getByRole("link", { name: "Permissions", exact: true })
      .hover();

    await expect
      .poll(() => prefetched, { message: "the pointed-at section is" })
      .toContain(`${base}/permissions`);
    expect(prefetched, "a section nobody pointed at is not").not.toContain(
      `${base}/audit`,
    );
  });

  // The Inbox has no loading boundary (ADR-0358): React holds what
  // replaces a fallback for 300 ms, by which time the menu's number has
  // read the tasks and the list reads them again.
  test("opens the Inbox on the read the menu's number makes", async ({
    page,
    signedIn,
  }) => {
    await page.goto(`/console/orgs/${signedIn.orgSlug}/teams`);
    await page.waitForLoadState("networkidle");
    const read: string[] = [];
    page.on("request", (request) => {
      const { pathname } = new URL(request.url());
      if (pathname.endsWith("/reads/cowork/listMyTasks")) read.push(pathname);
    });

    // The notices are the Inbox's own read, sent after its tasks.
    const listed = page.waitForRequest(/\/reads\/cowork\/listMyNotices/);
    // Not pointed at first, so nothing of the route is held yet.
    await page
      .locator('a[href^="/console/inbox"]:visible')
      .dispatchEvent("click");
    await listed;

    expect(read).toHaveLength(1);
  });
});
