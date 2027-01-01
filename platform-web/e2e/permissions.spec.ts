import type { APIRequestContext, Locator, Page } from "@playwright/test";
import { z } from "zod";

import { axeViolations, expectHydrated, useTheme } from "./axe";
import { expect, holdSession, test } from "./fixtures";
import { seedMember, type Seed } from "./seed";
import { formatGrn } from "../src/lib/grn";

/**
 * Opens a tab of a rule's page and waits until it is the one shown. A
 * click taken before React hydrated the page is dropped, not queued.
 */
async function openTab(page: Page, name: string | RegExp): Promise<void> {
  const tab = page.getByRole("link", { name, exact: true });
  await expect(async () => {
    await tab.click();
    await expect(tab).toHaveAttribute("aria-current", "page", {
      timeout: 1_000,
    });
  }).toPass({ timeout: 15_000 });
}

/**
 * Clicks a control that only works once React has hydrated it, and
 * waits for what it opens. It is clicked once: what it opens may wait
 * on a navigation and a read, and the control is gone by then.
 */
async function clickToOpen(control: Locator, opened: Locator): Promise<void> {
  await expectHydrated(control.page());
  await control.click();
  await expect(opened).toBeVisible({ timeout: 15_000 });
}

/** The rule list's row of a rule, by its name. */
function ruleRow(page: Page, name: string): Locator {
  return page.getByRole("row").filter({
    has: page.getByRole("button", { name, exact: true }),
  });
}

/** How the list names the role the owner of the organization holds. */
function ownersRule(seed: Seed): string {
  return `${seed.nickname}'s role`;
}

/** The editor's text, not the panel that holds it. */
function code(page: Page): Locator {
  return page.getByRole("textbox", { name: "Rule code" });
}

/** Opens the editor on its code. */
async function writeCode(page: Page): Promise<void> {
  await clickToOpen(
    page.getByRole("button", { name: "Code", exact: true }),
    code(page),
  );
}

/** One Cedar `forbid` over an action, which a guardrail holds. */
function forbid(action: string): string {
  return `forbid (principal, action == Iam::Action::"${action}", resource);`;
}

const CreatedPolicy = z.object({ id: z.string() });
const AuditKinds = z.object({
  records: z.array(z.object({ kind: z.string() })),
});

/**
 * Creates a guardrail through the API the console calls, for a test
 * whose subject is what the console does with it. Answers its
 * identifier.
 */
async function createGuardrail(
  request: APIRequestContext,
  seed: Seed,
  name: string,
  action = "bot.activate",
): Promise<string> {
  const created = await request.post(
    `/api/v1/orgs/${seed.orgSlug}/iam-policies`,
    {
      data: { name, body: { kind: "guardrail", text: forbid(action) } },
    },
  );
  expect(created.status()).toBe(201);
  return CreatedPolicy.parse(await created.json()).id;
}

/** Creates a role link of the seeded team over the organization. */
async function createRoleLink(
  request: APIRequestContext,
  seed: Seed,
  name: string,
): Promise<string> {
  const created = await request.post(
    `/api/v1/orgs/${seed.orgSlug}/iam-policies`,
    {
      data: {
        name,
        body: {
          kind: "role-link",
          roleLink: {
            role: "admin",
            scope: "organization",
            principal: formatGrn(seed.orgSlug, "iam", "group", "engineering"),
            resource: formatGrn("root", "iam", "org", seed.orgSlug),
          },
        },
      },
    },
  );
  expect(created.status()).toBe(201);
  return CreatedPolicy.parse(await created.json()).id;
}

/** Stores a second version of a guardrail, which is not the default. */
async function storeVersion(
  request: APIRequestContext,
  seed: Seed,
  policy: string,
  action: string,
): Promise<void> {
  const saved = await request.post(
    `/api/v1/orgs/${seed.orgSlug}/iam-policies/${policy}/versions`,
    { data: { body: { kind: "guardrail", text: forbid(action) } } },
  );
  expect(saved.status()).toBe(201);
}

test.describe("permissions", () => {
  test("lists the rules in one table, each opening its page", async ({
    page,
    signedIn,
  }) => {
    const guardrail = await createGuardrail(
      page.request,
      signedIn,
      "Deny project deletion",
    );
    await createRoleLink(page.request, signedIn, "Engineering admins");

    await page.goto(`/console/orgs/${signedIn.orgSlug}/permissions`);

    const row = ruleRow(page, "Deny project deletion");
    await expect(row).toContainText("Block");
    await expect(row).toContainText("Draft");
    await expect(row).toContainText("Added by hand");
    await expect(ruleRow(page, "Engineering admins")).toContainText("Allow");
    // The platform's own rules stand in the same table.
    await expect(ruleRow(page, ownersRule(signedIn))).toBeVisible();

    await clickToOpen(
      page.getByRole("button", {
        name: "Deny project deletion",
        exact: true,
      }),
      page.getByRole("heading", { level: 1, name: "Deny project deletion" }),
    );
    await expect(page).toHaveURL(
      `/console/orgs/${signedIn.orgSlug}/permissions/${guardrail}`,
    );
  });

  test("shows a role link's role, subject and what it is over", async ({
    page,
    signedIn,
  }) => {
    const roleLink = await createRoleLink(
      page.request,
      signedIn,
      "Engineering admins",
    );

    await page.goto(
      `/console/orgs/${signedIn.orgSlug}/permissions/${roleLink}`,
    );

    const rule = page.getByRole("region", { name: "Engineering admins" });
    await expect(rule.getByText("Role: Admin")).toBeVisible();
    await expect(rule.getByText("Engineering", { exact: true })).toBeVisible();
    // A role is changed where it was given.
    await expect(rule.getByRole("button", { name: "Edit" })).toHaveCount(0);
  });

  test("applies a draft, then puts another version in use", async ({
    page,
    signedIn,
  }) => {
    const policy = await createGuardrail(
      page.request,
      signedIn,
      "Deny project deletion",
    );
    await storeVersion(page.request, signedIn, policy, "bot.configure");
    await page.goto(`/console/orgs/${signedIn.orgSlug}/permissions/${policy}`);
    await expectHydrated(page);
    await expect(page.getByText("Draft", { exact: true })).toBeVisible();

    await clickToOpen(
      page.getByRole("button", { name: "Apply", exact: true }),
      page.getByRole("alertdialog"),
    );
    await page
      .getByRole("alertdialog")
      .getByRole("button", { name: "Apply", exact: true })
      .click();

    await expect(page.getByText("Draft", { exact: true })).toHaveCount(0);
    await expect(
      page.getByRole("button", { name: "Apply", exact: true }),
    ).toHaveCount(0);

    await openTab(page, /^Versions/);
    await page.getByRole("radio", { name: "v2" }).check();
    await page.getByRole("button", { name: "Use this version" }).click();
    await page
      .getByRole("alertdialog", { name: "Use v2?" })
      .getByRole("button", { name: "Apply", exact: true })
      .click();

    await expect(
      page.getByRole("row", { name: /v2/ }).getByText("In use"),
    ).toBeVisible();

    // The version in use says when it was written.
    await expect(
      page.getByText(/^v2, today \d{1,2}:\d\d\s[AP]M, /),
    ).toBeVisible();

    // The history is the audit record kept to this one rule.
    await openTab(page, "History");
    await expect(
      page.getByRole("row", { name: /Applied v2/ }).first(),
    ).toBeVisible();
    await expect(
      page.getByRole("row", { name: /Created the draft/ }),
    ).toBeVisible();
  });

  test("creates a rule in the editor, appends a version and applies it", async ({
    page,
    signedIn,
  }) => {
    const base = `/console/orgs/${signedIn.orgSlug}/permissions`;
    await page.goto(base);
    await clickToOpen(
      page.getByRole("button", { name: "Create rule" }),
      page.getByRole("heading", { level: 1, name: "Create rule" }),
    );
    await expect(page).toHaveURL(`${base}/new`);

    await page.getByRole("textbox", { name: "Name" }).fill("Deny activation");
    await page.getByRole("radio", { name: /^Block/ }).check();
    await writeCode(page);
    // Text the service cannot parse is said at the editor, with what
    // was typed kept, and nothing is saved.
    await code(page).fill("not cedar");
    await expect(page.getByText(/^Problems: /)).toBeVisible();
    await expect(code(page)).toHaveText("not cedar");
    await page.getByRole("button", { name: /^Save/ }).click();
    await expect(code(page)).toHaveAttribute("aria-invalid", "true");
    await expect(page).toHaveURL(`${base}/new`);
    await expect(code(page)).toHaveText("not cedar");

    // The control: Cedar the service parses is stored, as a draft.
    await code(page).fill(forbid("bot.activate"));
    await expect(page.getByText("No problems")).toBeVisible();
    await page.getByRole("button", { name: /^Save/ }).click();
    await expect(page).toHaveURL(new RegExp(`${base}/p-[0-9a-f]+$`));
    await expect(
      page.getByRole("heading", { level: 1, name: "Deny activation" }),
    ).toBeVisible();
    await expect(page.getByText("Draft", { exact: true })).toBeVisible();
    const policy = page.url().split("/").pop();

    await clickToOpen(
      page.getByRole("button", { name: "Edit", exact: true }),
      page.getByRole("heading", { level: 1, name: "Edit Deny activation" }),
    );
    await expect(page).toHaveURL(`${base}/${policy}/new-version`);
    await writeCode(page);
    await expect(code(page)).toContainText(
      'action == Iam::Action::"bot.activate"',
    );
    await code(page).fill(forbid("bot.configure"));
    await expect(page.getByText("No problems")).toBeVisible();
    await page.getByRole("button", { name: /^Save/ }).click();
    await expect(page).toHaveURL(`${base}/${policy}`);

    // Stored, and not the one in use.
    await openTab(page, /^Versions/);
    await expect(page.getByRole("radio", { name: "v2" })).toBeVisible();
    await clickToOpen(
      page.getByRole("button", { name: "Apply", exact: true }),
      page.getByRole("alertdialog"),
    );
    await page
      .getByRole("alertdialog")
      .getByRole("button", { name: "Apply", exact: true })
      .click();

    await expect(
      page.getByRole("row", { name: /v1/ }).getByText("In use"),
    ).toBeVisible();
  });

  test("tests an unsaved rule and records it as a trial", async ({
    page,
    signedIn,
  }) => {
    const org = `/console/orgs/${signedIn.orgSlug}`;
    await page.goto(`${org}/permissions/new`);
    await expectHydrated(page);
    await page.getByRole("radio", { name: /^Block/ }).check();
    await writeCode(page);
    await code(page).fill(forbid("org.read"));
    await expect(page.getByText("No problems")).toBeVisible();
    await page.getByRole("button", { name: "Test permissions" }).click();
    const dialog = page.getByRole("dialog");
    // The rule's own permission is picked already; add a second one.
    const picker = dialog.getByRole("group", { name: "Permission" });
    await picker
      .getByRole("combobox", { name: "Add" })
      .selectOption("iam:org.update");
    await dialog.getByRole("button", { name: "Test", exact: true }).click();
    const rows = dialog.getByRole("table").getByRole("row");
    await expect(rows).toHaveCount(3);
    await expect(rows.nth(1)).toContainText("Allow");
    await expect(rows.nth(1)).toContainText("Block");
    expect(await axeViolations(page, ['[role="dialog"]'])).toEqual([]);

    // Nothing is stored, and the audit records say it was a trial.
    await page.goto(`${org}/permissions`);
    // The control: the list is read, and holds the owner's role link.
    await expect(ruleRow(page, ownersRule(signedIn))).toBeVisible();
    await expect(
      // A rule saved from the editor would stand here as a draft.
      page.getByRole("row").filter({ hasText: "Draft" }),
    ).toHaveCount(0);
    // Each permission asked is a trial of its own, which the API alone
    // reads: the access log leaves trials out (ADR-0473 decision 11).
    const records = await page.request.get(
      `/api/v1/orgs/${signedIn.orgSlug}/audit-records`,
    );
    expect(records.status()).toBe(200);
    const kinds = AuditKinds.parse(await records.json()).records.map(
      (record) => record.kind,
    );
    expect(kinds.filter((kind) => kind === "trial")).toHaveLength(2);
  });

  test("offers the two effects when creating, and no role link", async ({
    page,
    signedIn,
  }) => {
    await page.goto(`/console/orgs/${signedIn.orgSlug}/permissions/new`);
    await expectHydrated(page);

    // A team is given a role on its own page (ADR-0363).
    await expect(page.getByRole("radio", { name: /Role link/ })).toHaveCount(0);
    await expect(page.getByRole("radio", { name: /^Allow/ })).toBeVisible();
    await expect(page.getByRole("radio", { name: /^Block/ })).toBeVisible();
  });

  test("deletes a rule after a confirmation, and opens the list without it", async ({
    page,
    signedIn,
  }) => {
    const policy = await createGuardrail(
      page.request,
      signedIn,
      "Deny project deletion",
    );
    await page.goto(`/console/orgs/${signedIn.orgSlug}/permissions/${policy}`);
    await expectHydrated(page);

    await clickToOpen(
      page.getByRole("button", { name: "More" }),
      page.getByRole("menuitem", { name: "Delete" }),
    );
    await page.getByRole("menuitem", { name: "Delete" }).click();
    await page
      .getByRole("alertdialog", { name: "Delete Deny project deletion?" })
      .getByRole("button", { name: "Delete", exact: true })
      .click();

    await expect(page).toHaveURL(
      `/console/orgs/${signedIn.orgSlug}/permissions`,
    );
    // The control: the list is read, and holds the owner's role link
    // an organization is created with.
    await expect(ruleRow(page, ownersRule(signedIn))).toBeVisible();
    await expect(ruleRow(page, "Deny project deletion")).toHaveCount(0);
  });

  test("shows a member who may not read the rules a refusal", async ({
    page,
    context,
    signedIn,
    baseURL,
  }) => {
    await createGuardrail(page.request, signedIn, "Deny project deletion");
    const permissions = `/console/orgs/${signedIn.orgSlug}/permissions`;
    // The control: the owner reads the list.
    await page.goto(permissions);
    await expect(ruleRow(page, "Deny project deletion")).toBeVisible();

    const member = await seedMember(signedIn);
    await context.clearCookies();
    await holdSession(context, baseURL, member.sessionToken);

    await page.goto(permissions);
    await expect(
      page.getByText("Could not load. You do not have permission to do this.", {
        exact: true,
      }),
    ).toBeVisible();
    // A refused list is not an empty one.
    await expect(page.getByText("No rules", { exact: true })).toBeHidden();
    await expect(page.getByRole("button", { name: "Create rule" })).toHaveCount(
      0,
    );
  });

  test("offers a member no write control on a rule's page", async ({
    page,
    context,
    signedIn,
    baseURL,
  }) => {
    const policy = await createGuardrail(
      page.request,
      signedIn,
      "Deny project deletion",
    );
    const policyPage = `/console/orgs/${signedIn.orgSlug}/permissions/${policy}`;
    const writes = ["Apply", "Edit", "More"].map((name) =>
      page.getByRole("button", { name, exact: true }),
    );
    // The control: the owner is offered the writes and the removal, so
    // the absence below is the member's and not the page's.
    await page.goto(policyPage);
    for (const write of writes) await expect(write).toBeVisible();

    const member = await seedMember(signedIn);
    await context.clearCookies();
    await holdSession(context, baseURL, member.sessionToken);

    await page.goto(policyPage);
    await expect(
      page.getByText("Could not load. You do not have permission to do this.", {
        exact: true,
      }),
    ).toBeVisible();
    for (const write of writes) await expect(write).toHaveCount(0);
  });
});

test.describe("permissions accessibility", () => {
  // A row is opened by its rule's name, whose press area is the row's.
  // axe's target-size passes a target under 24px spaced off its
  // neighbours, so the row is measured as well as scanned.
  test("the rules' rows are 24px targets", async ({ page, signedIn }) => {
    for (const name of ["Deny project deletion", "Deny project renames"]) {
      await createGuardrail(page.request, signedIn, name);
    }
    await page.goto(`/console/orgs/${signedIn.orgSlug}/permissions`);
    const rows = page
      .getByRole("row")
      .filter({ has: page.getByRole("button") });
    await expect(ruleRow(page, "Deny project renames")).toBeVisible();
    // The two made here and the role link the owner is given.
    await expect.poll(() => rows.count()).toBeGreaterThanOrEqual(3);

    for (const row of await rows.all()) {
      const box = await row.boundingBox();
      expect(box?.width).toBeGreaterThanOrEqual(24);
      expect(box?.height).toBeGreaterThanOrEqual(24);
    }
    // WCAG 2.2 AA, which carries target-size.
    expect(await axeViolations(page)).toEqual([]);
  });

  /**
   * What the area's routes read: a guardrail with a stored v2 beside
   * the default v1, so a diff has both kinds of line to scan.
   */
  async function seedArea(request: APIRequestContext, signedIn: Seed) {
    const policy = await createGuardrail(
      request,
      signedIn,
      "Deny project deletion",
    );
    await storeVersion(request, signedIn, policy, "bot.configure");
    return { base: `/console/orgs/${signedIn.orgSlug}/permissions`, policy };
  }

  // One test reads one of these: a route, a tab of the policy page, or
  // a state a step on it reaches. `reach` waits for what the scan
  // reads, and `include` limits the scan to a dialog.
  const views: {
    name: string;
    path: (area: Awaited<ReturnType<typeof seedArea>>) => string;
    title: RegExp;
    reach?: (page: Page) => Promise<void>;
    include?: string[];
  }[] = [
    {
      name: "the rule list",
      path: (a) => a.base,
      title: /^Permissions/,
      reach: (page) =>
        expect(ruleRow(page, "Deny project deletion")).toBeVisible(),
    },
    {
      name: "a rule",
      path: (a) => `${a.base}/${a.policy}`,
      title: /^Deny project deletion$/,
    },
    {
      name: "a rule's Versions tab",
      path: (a) => `${a.base}/${a.policy}`,
      title: /^Deny project deletion$/,
      reach: (page) => openTab(page, /^Versions/),
    },
    {
      name: "a stored version's dialog",
      path: (a) => `${a.base}/${a.policy}`,
      title: /^Deny project deletion$/,
      reach: async (page) => {
        await openTab(page, /^Versions/);
        await page
          .getByRole("row", { name: /v1/ })
          .getByRole("button", { name: /^View/ })
          .click();
        await expect(page.getByRole("dialog")).toBeVisible();
      },
      include: ['[role="dialog"]'],
    },
    {
      name: "a diff against the version in use",
      path: (a) => `${a.base}/${a.policy}`,
      title: /^Deny project deletion$/,
      // v2 against v1, which is in use: removed and added lines on their tints.
      reach: async (page) => {
        await openTab(page, /^Versions/);
        await page
          .getByRole("row", { name: /v2/ })
          .getByRole("button", { name: /^Compare/ })
          .click();
        const diff = page.getByRole("dialog").getByLabel("Changes");
        await expect(diff).toContainText("bot.configure");
        await expect(diff).toContainText("bot.activate");
      },
      include: ['[role="dialog"]'],
    },
    {
      name: "the new rule editor",
      path: (a) => `${a.base}/new`,
      title: /^Create rule$/,
      reach: writeCode,
    },
    {
      name: "a rule's editor",
      path: (a) => `${a.base}/${a.policy}/new-version`,
      title: /^Edit /,
      // The text is checked once it is shown.
      reach: async (page) => {
        await expect(page.getByText("No problems")).toBeVisible();
        await writeCode(page);
      },
    },
  ];

  for (const theme of ["light", "dark"] as const) {
    for (const view of views) {
      test(`${view.name} passes axe in the ${theme} theme`, async ({
        page,
        signedIn,
      }) => {
        await useTheme(page, theme);
        const path = view.path(await seedArea(page.request, signedIn));
        await page.goto(path);
        await expect(
          page.getByRole("heading", { level: 1, name: view.title }),
        ).toBeVisible();
        await expectHydrated(page);
        await view.reach?.(page);
        expect(await axeViolations(page, view.include)).toEqual([]);
      });
    }
  }
});
