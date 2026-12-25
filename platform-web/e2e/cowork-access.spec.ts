import { expectHydrated } from "./axe";
import { makePage, mayRead, readSharing, shareOnly } from "./cowork";
import { expect, holdSession, test } from "./fixtures";
import { seedMember } from "./seed";

test("a page taken from its reader closes, and what they had not kept is theirs to copy", async ({
  page,
  browser,
  baseURL,
  signedIn,
}) => {
  const member = await seedMember(signedIn);
  const made = await makePage(signedIn, {
    title: "Launch plan",
    body: "Ship it on Monday",
  });
  await shareOnly(signedIn, made.id, [
    { recipient: member.userGrn, role: "edit" },
  ]);
  const address = `/console/orgs/${signedIn.orgSlug}/cowork/${made.id}`;

  const theirs = await browser.newContext({ baseURL });
  await holdSession(theirs, baseURL, member.sessionToken);
  const reader = await theirs.newPage();
  // The clock is the test's, so the read that finds the page gone comes
  // after the reader has written.
  await reader.clock.install();
  await reader.goto(address);
  await expectHydrated(reader);
  const title = reader.getByRole("textbox", { name: "Title" });
  await expect(title).not.toHaveAttribute("aria-readonly", "true");
  await reader.clock.pauseAt(Date.now() + 1000);

  // The owner takes the access back in their own tab.
  await page.goto(address);
  await expectHydrated(page);
  await page
    .getByRole("button", { name: /^(Share|Everyone|\d+ people)/ })
    .click();
  const row = page
    .getByRole("dialog", { name: "Share “Launch plan”" })
    .getByRole("listitem")
    .filter({ hasText: member.nickname });
  await row.getByRole("button", { name: "Edit" }).click();
  await page.getByRole("menuitem", { name: "Remove" }).click();
  await expect
    .poll(async () =>
      (await readSharing(signedIn, made.id)).shares.map((s) => s.recipient),
    )
    .not.toContain(member.userGrn);
  // The list drops them a moment before their reads are refused, and the
  // stopped clock lets the reader's page read once.
  await expect.poll(() => mayRead(member, signedIn, made.id)).toBe(false);

  await title.click();
  await reader.keyboard.press("End");
  await reader.keyboard.type(" for Friday");
  await reader.clock.runFor(10_000);

  await expect(
    reader.getByText("You can no longer read this page."),
  ).toBeVisible();
  await expect(title).toHaveCount(0);
  const kept = reader.getByRole("region", {
    name: /^What you had here was not kept/,
  });
  await expect(kept).toContainText("for Friday");
  await kept.getByRole("button", { name: "Discard" }).click();
  await expect(kept).toHaveCount(0);
  await theirs.close();
});

test("what a reader had not kept when they left a page is still theirs after losing it", async ({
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
  await shareOnly(signedIn, made.id, [
    { recipient: member.userGrn, role: "edit" },
  ]);
  const address = `/console/orgs/${signedIn.orgSlug}/cowork/${made.id}`;
  await context.clearCookies();
  await holdSession(context, baseURL, member.sessionToken);
  await page.goto(address);
  await expectHydrated(page);
  const title = page.getByRole("textbox", { name: "Title" });
  await expect(title).not.toHaveAttribute("aria-readonly", "true");

  // No write gets out, and they leave the page all the same.
  await page.route("**/*", (route) =>
    route.request().method() === "POST" ? route.abort() : route.fallback(),
  );
  await title.click();
  await page.keyboard.press("End");
  await page.keyboard.type(" for Friday");
  // The entered menu's Find looks through pages and files alone; Ctrl+K
  // holds the trash.
  await page.keyboard.press("Control+k");
  await page.getByRole("option", { name: "Trash" }).click();
  await expect(page).toHaveURL(/\/cowork\/trash$/);

  await shareOnly(signedIn, made.id, [
    { recipient: signedIn.userGrn, role: "manage" },
  ]);
  await page.unroute("**/*");
  await page.goBack();

  const kept = page.getByRole("region", {
    name: /^What you had here was not kept/,
  });
  await expect(kept).toContainText("for Friday");
  await kept.getByRole("button", { name: "Discard" }).click();
  await expect(kept).toHaveCount(0);
});
