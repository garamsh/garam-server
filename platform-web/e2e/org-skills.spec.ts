import { createHash, randomBytes } from "node:crypto";

import type { Page } from "@playwright/test";
import { Client } from "pg";

import { expectHydrated } from "./axe";
import { writeBody } from "./cowork";
import { expect, test } from "./fixtures";
import { seedMember, type Seed } from "./seed";

/** Calls the api as `who`, a session's cookie or a bot's credential. */
async function call(
  who: { session: string } | { bot: string },
  method: string,
  path: string,
  body?: unknown,
) {
  const answer = await fetch(`${process.env.GARAM_API_URL}/v1${path}`, {
    method,
    headers: {
      "content-type": "application/json",
      ...("bot" in who
        ? { authorization: `Bearer ${who.bot}` }
        : { cookie: `garam_session=${who.session}` }),
    },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const text = await answer.text();
  let said: Record<string, unknown> = {};
  try {
    said = JSON.parse(text) as Record<string, unknown>;
  } catch {
    // A 204 and a plain 404 say nothing.
  }
  return { status: answer.status, said };
}

/**
 * A seat of the organization that `member` holds, and the credential of
 * the bot in it, stored as garam stores one: by its hash.
 */
async function seatBot(
  seed: Seed,
  member: { sessionToken: string; userGrn: string },
) {
  const owner = { session: seed.sessionToken };
  const held = { session: member.sessionToken };
  const orgPath = `/orgs/${seed.orgSlug}`;
  const made = await call(owner, "POST", `${orgPath}/seats`, {
    terms: {
      name: "Reviewer",
      job: "Reads pull requests",
      instructions: "Read each one.",
    },
  });
  expect(made.status, JSON.stringify(made.said)).toBe(201);
  const seatId = String(made.said.id);
  const asked = await call(owner, "POST", `${orgPath}/seat-requests`, {
    seat: seatId,
    member: member.userGrn,
    version: made.said.version,
    rights: [],
  });
  expect(asked.status, JSON.stringify(asked.said)).toBeLessThan(300);
  const request = (asked.said.request as { id: string }).id;
  const accepted = await call(
    held,
    "POST",
    `${orgPath}/seat-requests/${request}/acceptance`,
    {
      version: made.said.version,
      pc: { id: "e2e-pc", name: "A PC" },
      isolation: "isolated",
      ai: { engine: "claude-code", model: "claude-opus-5-6" },
    },
  );
  expect(accepted.status, JSON.stringify(accepted.said)).toBeLessThan(300);
  const seats = await call(held, "GET", "/me/bot-seats");
  const [mine] = seats.said.seats as { bot: string }[];
  const bot = mine!.bot;
  const seat = seatId.split("/").at(-1)!;
  const token = `garam_rbt_${randomBytes(32).toString("hex")}`;
  const client = new Client({
    connectionString: process.env.GARAM_E2E_DATABASE_URL,
  });
  await client.connect();
  try {
    await client.query(
      `INSERT INTO registered_bot_credentials (bot_grn, token_hash) VALUES ($1, $2)`,
      [bot, createHash("sha256").update(token).digest("hex")],
    );
  } finally {
    await client.end();
  }
  return {
    bot: { bot: token },
    accept: async (skill: string, version: number) => {
      const done = await call(
        held,
        "POST",
        `${orgPath}/seats/${seat}/skills/acceptance`,
        { items: [{ skill, version }] },
      );
      expect(done.status, JSON.stringify(done.said)).toBe(204);
    },
  };
}

/** Applies what the skill's page says now, to every bot the first time. */
async function apply(page: Page, version: number) {
  await page.getByRole("button", { name: "Review and apply" }).click();
  const dialog = page.getByRole("dialog", { name: "Apply Refunds" });
  if (version === 1) {
    await dialog.getByRole("radio", { name: "All bots" }).check();
  }
  await dialog.getByRole("button", { name: `Apply v${version}` }).click();
  await expect(dialog).toBeHidden();
}

test.describe("organization skills", () => {
  test("a bot is given what was applied, not what the page says", async ({
    page,
    signedIn,
  }) => {
    const orgPath = `/orgs/${signedIn.orgSlug}`;
    const member = await seedMember(signedIn);
    const seated = await seatBot(signedIn, member);

    await page.goto(`/console/orgs/${signedIn.orgSlug}/skills`);
    await expectHydrated(page);
    await page.getByRole("button", { name: "New skill" }).click();
    const dialog = page.getByRole("dialog", { name: "New skill" });
    await dialog.getByLabel("Name").fill("Refunds");
    await dialog.getByRole("button", { name: "Create" }).click();
    await expect(page).toHaveURL(/\/cowork/);
    const listed = await call(
      { session: signedIn.sessionToken },
      "GET",
      `${orgPath}/skills`,
    );
    const skill = (listed.said.items as { id: string }[])[0]!.id;
    await writeBody(signedIn, skill, "Ask first.\n");

    const settings = `/console/orgs/${signedIn.orgSlug}/skills/${skill}`;
    await page.goto(settings);
    await expectHydrated(page);
    await apply(page, 1);
    await seated.accept(skill, 1);
    const read = () =>
      call(seated.bot, "GET", `${orgPath}/bot-skills/${skill}`);
    expect((await read()).said.body).toBe("Ask first.\n");

    await writeBody(
      { ...signedIn, sessionToken: member.sessionToken },
      skill,
      "Ask twice.\n",
    );
    expect((await read()).said.body).toBe("Ask first.\n");

    await page.goto(settings);
    await expectHydrated(page);
    await apply(page, 2);
    await seated.accept(skill, 2);
    expect((await read()).said.body).toBe("Ask twice.\n");

    await page.getByRole("switch", { name: "Use Refunds" }).click();
    await expect(
      page.getByRole("switch", { name: "Use Refunds" }),
    ).not.toBeChecked();
    await expect.poll(async () => (await read()).status).toBe(404);
  });
});
