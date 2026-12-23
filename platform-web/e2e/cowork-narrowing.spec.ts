import type { Page } from "@playwright/test";

import { expectHydrated } from "./axe";
import { makePage, readSharing, shareOnly } from "./cowork";
import { expect, test } from "./fixtures";
import { type Seed, seedMember } from "./seed";

// A change to who a page is shared with leaves alone whether only those
// listed reach it, which is the checkbox's to set.

async function api(seed: Seed, method: string, path: string, body?: unknown) {
  const answer = await fetch(
    `${process.env.GARAM_API_URL}/v1/orgs/${seed.orgSlug}${path}`,
    {
      method,
      headers: {
        "content-type": "application/json",
        cookie: `garam_session=${seed.sessionToken}`,
      },
      body: body === undefined ? undefined : JSON.stringify(body),
    },
  );
  expect(answer.ok, `${method} ${path}: ${answer.status}`).toBe(true);
}

/** Opens a page's share window. */
async function openShare(page: Page, seed: Seed, id: string) {
  await page.goto(`/console/orgs/${seed.orgSlug}/cowork/${id}`);
  await expectHydrated(page);
  await page
    .getByRole("button", { name: /^(Share|Everyone|\d+ people)/ })
    .click();
  return page.getByRole("dialog", { name: /^Share / });
}

/** Changes the role of the line naming `who` from Edit to Comment. */
async function toComment(page: Page, who: string) {
  await page
    .getByRole("dialog", { name: /^Share / })
    .getByRole("listitem")
    .filter({ hasText: who })
    .getByRole("button", { name: "Edit" })
    .click();
  await page.getByRole("menuitem", { name: "Comment" }).click();
}

const roleOf = async (seed: Seed, id: string, who: string) =>
  (await readSharing(seed, id)).shares.find((s) => s.recipient === who)?.role;

test("a role changed on a narrowed page leaves it narrowed, though another narrowed it since it was read", async ({
  page,
  signedIn,
}) => {
  const member = await seedMember(signedIn);
  const made = await makePage(signedIn, { title: "Launch plan" });
  const shares = [
    { recipient: signedIn.userGrn, role: "manage" as const },
    { recipient: member.userGrn, role: "edit" as const },
  ];
  await api(signedIn, "PUT", `/cowork/nodes/${made.id}/sharing`, {
    shares,
    listedOnly: false,
  });
  await openShare(page, signedIn, made.id);

  // Another manager narrows it while this window is open.
  await shareOnly(signedIn, made.id, shares);
  await toComment(page, member.nickname);

  await expect
    .poll(() => roleOf(signedIn, made.id, member.userGrn))
    .toBe("comment");
  expect((await readSharing(signedIn, made.id)).listedOnly).toBe(true);
});

test("a page under a narrowed one is not narrowed by a change to its list, and keeps its public link", async ({
  page,
  signedIn,
}) => {
  const member = await seedMember(signedIn);
  const team = `grn:${signedIn.orgSlug}/iam/group/engineering`;
  await api(signedIn, "POST", "/groups/engineering/members", {
    memberGrn: member.userGrn,
  });
  const top = await makePage(signedIn, { title: "Plans" });
  await shareOnly(signedIn, top.id, [
    { recipient: signedIn.userGrn, role: "manage" },
    { recipient: team, role: "edit" },
  ]);
  const made = await makePage(signedIn, {
    title: "Launch plan",
    parent: top.id,
  });
  await api(signedIn, "PUT", `/cowork/nodes/${made.id}/publication`);

  // Somebody the team already takes in is named on the page under.
  const dialog = await openShare(page, signedIn, made.id);
  await dialog
    .getByRole("textbox", { name: "Add people, bots or teams" })
    .fill(member.nickname);
  await dialog.getByRole("button", { name: member.nickname }).click();

  await expect
    .poll(() => roleOf(signedIn, made.id, member.userGrn))
    .toBe("edit");
  const after = await readSharing(signedIn, made.id);
  expect(after.listedOnly).toBe(false);
  expect(after).toHaveProperty("publication");
});
