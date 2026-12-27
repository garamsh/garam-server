import type { APIRequestContext } from "@playwright/test";
import { z } from "zod";

import { axeViolations, expectHydrated } from "./axe";
import { expect, test } from "./fixtures";
import type { Seed } from "./seed";

/** A policy in the test's organization, for the routes that read one. */
async function seedPolicy(request: APIRequestContext, signedIn: Seed) {
  const created = await request.post(
    `/api/v1/orgs/${signedIn.orgSlug}/iam-policies`,
    {
      data: {
        name: "Deny project deletion",
        body: {
          kind: "guardrail",
          text: 'forbid (principal, action == Iam::Action::"bot.activate", resource);',
        },
      },
    },
  );
  expect(created.status()).toBe(201);
  const { id } = z.object({ id: z.string() }).parse(await created.json());
  return {
    base: `/console/orgs/${signedIn.orgSlug}/permissions`,
    policy: id,
  };
}

// The Permissions area at 390px: every route lays out inside the
// screen, tables included, and passes axe as a phone shows it. One test
// reads one route.
const routes: {
  name: string;
  path: (area: Awaited<ReturnType<typeof seedPolicy>>) => string;
  shows: string;
}[] = [
  {
    name: "the rule list",
    path: (a) => a.base,
    shows: "Deny project deletion",
  },
  {
    name: "a rule",
    path: (a) => `${a.base}/${a.policy}`,
    shows: "Deny project deletion",
  },
  {
    name: "a rule's editor",
    path: (a) => `${a.base}/${a.policy}/new-version`,
    shows: "No problems",
  },
  {
    name: "the permission test",
    path: (a) => `${a.base}/try`,
    shows: "Draft to apply",
  },
];

test.describe("permissions on a phone", () => {
  for (const route of routes) {
    test(`${route.name} scrolls no wider than the screen and passes axe`, async ({
      page,
      signedIn,
    }) => {
      const path = route.path(await seedPolicy(page.request, signedIn));
      await page.goto(path);
      await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
      await expectHydrated(page);
      // What was read is on the screen before it is measured.
      await expect(page.getByText(route.shows).first()).toBeVisible();

      const overflow = await page.evaluate(
        () =>
          document.documentElement.scrollWidth -
          document.documentElement.clientWidth,
      );
      expect(overflow).toBeLessThanOrEqual(0);
      expect(await axeViolations(page)).toEqual([]);
    });
  }
});
