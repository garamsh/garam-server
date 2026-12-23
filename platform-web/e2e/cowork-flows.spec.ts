import { expectHydrated } from "./axe";
import { makePage, readComments, readPage, shareOnly } from "./cowork";
import { expect, holdSession, test } from "./fixtures";
import { seedMember } from "./seed";

// The ways from one screen to the next that no one screen's spec walks
// (ADR-0377, ADR-0379).

test("a mention on chosen words reaches the Inbox, opens the conversation, and is replied to and resolved", async ({
  page,
  context,
  baseURL,
  signedIn,
}) => {
  const member = await seedMember(signedIn);
  const made = await makePage(signedIn, {
    title: "Launch plan",
    body: "Monday",
  });
  await page.goto(`/console/orgs/${signedIn.orgSlug}/cowork/${made.id}`);
  await expectHydrated(page);
  await page
    .getByRole("textbox", { name: "Text" })
    .first()
    .dblclick({ position: { x: 8, y: 8 } });
  await page.getByRole("button", { name: "Comment", exact: true }).click();
  const begun = page.getByRole("dialog", { name: "Comment", exact: true });
  const box = begun.getByRole("textbox", { name: "Write a comment" });
  await box.pressSequentially(`@${member.nickname.slice(0, 4)}`);
  await page.getByRole("option", { name: member.nickname }).click();
  await box.pressSequentially(" is it firm?");
  await begun.getByRole("button", { name: "Send", exact: true }).click();
  await expect
    .poll(async () => (await readComments(signedIn, made.id)).threads?.length)
    .toBe(1);

  await context.clearCookies();
  await holdSession(context, baseURL, member.sessionToken);
  await page.goto(`/console/orgs/${signedIn.orgSlug}/mail`);
  await expectHydrated(page);
  await page.getByRole("tab", { name: /Notifications/ }).click();
  await page.getByRole("link", { name: /Launch plan.*Mention/ }).click();
  const opened = page.getByRole("dialog", { name: "All comments" });
  await expect(opened.getByText(/is it firm\?/)).toBeVisible();
  await opened.getByRole("textbox", { name: "Reply" }).fill("Yes, firm");
  await opened.getByRole("button", { name: "Send", exact: true }).click();
  await expect(opened.getByText("Yes, firm")).toBeVisible();
  await opened.getByRole("button", { name: "Resolve", exact: true }).click();
  await expect
    .poll(async () => (await readComments(signedIn, made.id)).threads?.length)
    .toBe(0);
});

test("changing whose task it is withdraws what it was asking", async ({
  page,
  context,
  baseURL,
  signedIn,
}) => {
  const first = await seedMember(signedIn);
  const second = await seedMember(signedIn);
  const made = await makePage(signedIn, {
    title: "Release",
    body: "Ship it on Monday",
  });
  const address = `/console/orgs/${signedIn.orgSlug}/cowork/${made.id}`;
  await page.goto(address);
  await expectHydrated(page);
  await page.getByRole("textbox", { name: "Text" }).first().click();
  await page.keyboard.press("End");
  await page.keyboard.press("Enter");
  await page.keyboard.type("/");
  await page.getByRole("option", { name: "New task" }).click();
  const draft = page.getByRole("dialog", { name: "New task" });
  await draft.getByRole("textbox", { name: "Title" }).fill("Which day?");
  await draft.getByRole("button", { name: "Assignee" }).click();
  await page.getByRole("menuitem", { name: first.nickname }).click();
  await draft.getByRole("textbox", { name: "Text" }).fill("Pick one");
  await draft.getByRole("button", { name: "Add a button" }).click();
  await draft.getByRole("textbox", { name: "Button label" }).fill("Monday");
  await draft.getByRole("button", { name: "Send" }).click();
  await expect(draft).toBeHidden();
  // A task's line is written as a link with no words.
  await expect
    .poll(async () => (await readPage(signedIn, made.id)).body)
    .toContain("[](");

  // On the task's own page whose it is is a property of it.
  // Until the task is read its line is a plain link to its page.
  await page.getByRole("button", { name: /^Which day\? ./ }).click();
  await page.getByRole("button", { name: "Open as page" }).click();
  await expect(page.getByRole("textbox", { name: "Title" })).toHaveText(
    "Which day?",
  );
  await page.getByRole("button", { name: first.nickname }).click();
  await page.getByRole("menuitem", { name: second.nickname }).click();

  await context.clearCookies();
  await holdSession(context, baseURL, first.sessionToken);
  await page.goto(`/console/orgs/${signedIn.orgSlug}/mail`);
  await expectHydrated(page);
  await expect(page.getByLabel("1 waiting for you")).toBeHidden();
  await context.clearCookies();
  await holdSession(context, baseURL, signedIn.sessionToken);
  await page.goto(address);
  await expectHydrated(page);
  // Until the task is read its line is a plain link to its page.
  await page.getByRole("button", { name: /^Which day\? ./ }).click();
  await expect(page.getByText("Withdrawn")).toBeVisible();
});

test("one given a page alone is told why it cannot be moved", async ({
  page,
  context,
  baseURL,
  signedIn,
}) => {
  const member = await seedMember(signedIn);
  const made = [];
  for (const title of ["First", "Second"]) {
    const one = await makePage(signedIn, { title });
    await shareOnly(signedIn, one.id, [
      { recipient: signedIn.userGrn, role: "manage" },
      { recipient: member.userGrn, role: "edit", pageOnly: true },
    ]);
    made.push(one);
  }
  await context.clearCookies();
  await holdSession(context, baseURL, member.sessionToken);
  await page.goto(`/console/orgs/${signedIn.orgSlug}/cowork/${made[0]!.id}`);
  await expectHydrated(page);
  // Either may stand first, and only that one can go down.
  const row = page.getByRole("treeitem", { name: /First|Second/ }).first();
  // A row's controls take no width until it is pointed at.
  await row.hover();
  await row.getByRole("button", { name: "Page menu" }).click();
  await page.getByRole("menuitem", { name: /Move down/ }).click();
  await expect(
    page.getByText(/Only this page is shared with you/),
  ).toBeVisible();
});
