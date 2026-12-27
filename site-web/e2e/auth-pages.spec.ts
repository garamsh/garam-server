import { expect, test } from "./fixtures";

import { axeViolations, useTheme } from "./axe";

// The signed-out routes in both themes, and the register form again
// with a refusal on one of its fields.
const ROUTES = [
  { path: "/", heading: "Make bots on your PC" },
  { path: "/login", heading: "Sign in to garam" },
  { path: "/register", heading: "Create an account" },
];

test.describe("signed-out pages", () => {
  for (const theme of ["light", "dark"] as const) {
    for (const route of ROUTES) {
      test(`${route.path} passes axe in the ${theme} theme`, async ({
        page,
      }) => {
        await useTheme(page, theme);
        await page.goto(route.path);
        await expect(
          page.getByRole("heading", { level: 1, name: route.heading }),
        ).toBeVisible();

        expect(await axeViolations(page)).toEqual([]);
      });
    }

    test(`the register form passes axe with a refusal on its field in the ${theme} theme`, async ({
      page,
    }) => {
      await useTheme(page, theme);
      await page.goto("/register");
      // A username the account rule refuses, so the refusal is the
      // form's own and needs no account to exist.
      await page.getByLabel("Username").fill("Not A Username");
      await page
        .getByLabel("Password", { exact: true })
        .fill("a-password-long-enough");
      await page.getByRole("button", { name: "Create account" }).click();
      await expect(page.getByLabel("I am 14 or older")).toHaveAttribute(
        "aria-invalid",
        "true",
      );
      expect(await axeViolations(page)).toEqual([]);
      await page.getByLabel("I am 14 or older").check();
      await page.getByLabel("I agree to the Terms of Service").check();
      await page.getByRole("button", { name: "Create account" }).click();

      const username = page.getByLabel("Username");
      await expect(username).toHaveAttribute("aria-invalid", "true");
      expect(await axeViolations(page)).toEqual([]);
    });
  }
});
