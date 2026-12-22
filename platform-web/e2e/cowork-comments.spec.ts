import { expectHydrated } from "./axe";
import { makePage, readComments } from "./cowork";
import { expect, holdSession, test } from "./fixtures";
import { seedMember } from "./seed";

// A comment one person writes reaches another who has the page open,
// whose answer and resolution come back (ADR-0379).
test("two people talk on a page and resolve the conversation", async ({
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
  const address = `/console/orgs/${signedIn.orgSlug}/cowork/${made.id}`;
  await page.goto(address);
  await expectHydrated(page);
  // The bubble's name ends with these words, after the count.
  const bubble = { name: /All comments$/ };

  await page.getByRole("button", bubble).click();
  const list = page.getByRole("dialog", { name: "All comments" });
  await list
    .getByRole("textbox", { name: "Write a comment" })
    .fill("Is Monday firm?");
  await list.getByRole("button", { name: "Send", exact: true }).click();
  await expect(list.getByText("Is Monday firm?")).toBeVisible();

  // The words still stand in the box until the comment is kept, so what
  // the page shows does not say it has arrived.
  await expect
    .poll(async () => (await readComments(signedIn, made.id)).threads!.length)
    .toBe(1);
  const thread = (await readComments(signedIn, made.id)).threads![0].id;

  const other = await browser.newContext({ baseURL });
  await holdSession(other, baseURL, member.sessionToken);
  const theirs = await other.newPage();
  await theirs.goto(`${address}?comment=${thread}`);
  const opened = theirs.getByRole("dialog", { name: "All comments" });
  await expect(opened.getByText("Is Monday firm?")).toBeVisible();
  await opened.getByRole("textbox", { name: "Reply" }).fill("Yes, Monday");
  await opened.getByRole("button", { name: "Send", exact: true }).click();

  // The page open on the other side reads it without being drawn again.
  await list.getByText("Is Monday firm?").click();
  const conversation = page.getByRole("dialog", { name: "All comments" });
  await expect(conversation.getByText("Yes, Monday")).toBeVisible({
    timeout: 15_000,
  });

  await conversation
    .getByRole("button", { name: "Resolve", exact: true })
    .click();
  await expect
    .poll(async () => {
      const now = await readComments(signedIn, made.id);
      return now.threads!.length;
    })
    .toBe(0);
  await other.close();
});
