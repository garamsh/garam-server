import { expectHydrated } from "./axe";
import {
  listVersions,
  makePage,
  readPage,
  readSharing,
  shareOnly,
  writeBody,
} from "./cowork";
import { expect, test } from "./fixtures";
import { seedMember } from "./seed";

test("names a version, takes a member's changes back and brings a page back with those inside, leaving who reaches it", async ({
  page,
  signedIn,
}) => {
  const member = await seedMember(signedIn);
  const theirs = { ...signedIn, sessionToken: member.sessionToken };
  const made = await makePage(signedIn, {
    title: "Release plan",
    body: "first draft",
  });
  const inside = await makePage(signedIn, {
    title: "Steps",
    body: "old steps",
    parent: made.id,
  });
  // A version holds what was inside it when it was last written, so the
  // page is written once more now that there is a page inside.
  await writeBody(signedIn, made.id, "agreed draft");
  await shareOnly(signedIn, made.id, [
    { recipient: member.userGrn, role: "edit" },
  ]);
  const sharing = await readSharing(signedIn, made.id);
  const address = `/console/orgs/${signedIn.orgSlug}/cowork/${made.id}`;
  const history = page.getByRole("dialog", { name: "Version history" });
  const openHistory = async () => {
    await page.goto(address);
    await expectHydrated(page);
    await page.getByTitle("Version history").click();
    await expect(history).toBeVisible();
  };
  const bodies = async () => [
    (await readPage(signedIn, made.id)).body,
    (await readPage(signedIn, inside.id)).body,
  ];

  // The page as it stands is viewed and named.
  await openHistory();
  await expect(history.getByText("agreed draft")).toBeVisible();
  await history.getByRole("textbox", { name: "Name it" }).fill("Agreed");
  await history.getByRole("button", { name: "Name it" }).click();
  await expect(history.getByRole("button", { name: /^Agreed/ })).toBeVisible();
  expect(
    (await listVersions(signedIn, made.id)).versions.length,
  ).toBeGreaterThan(0);

  // A member writes, and only what they wrote is taken back.
  await writeBody(theirs, made.id, "agreed draft\n\nmember line");
  await openHistory();
  await history.getByRole("button", { name: /^Agreed/ }).click();
  await history.getByRole("button", { name: "More" }).click();
  await page
    .getByRole("menuitem", {
      name: `Take back only ${member.nickname}'s changes`,
    })
    .click();
  await expect.poll(bodies).toEqual(["agreed draft", "old steps"]);

  // Both are written over, and both come back.
  await writeBody(signedIn, made.id, "second draft");
  await writeBody(signedIn, inside.id, "new steps");
  await openHistory();
  await history.getByRole("button", { name: /^Agreed/ }).click();
  await history.getByRole("button", { name: "More" }).click();
  await page
    .getByRole("menuitem", { name: "Bring back the pages inside too" })
    .click();
  await expect.poll(bodies).toEqual(["agreed draft", "old steps"]);
  await expect(page.getByRole("textbox", { name: "Text" })).toHaveText(
    "agreed draft",
  );

  expect(await readSharing(signedIn, made.id)).toEqual(sharing);
});
