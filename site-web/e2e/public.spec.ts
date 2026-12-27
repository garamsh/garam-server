import { expect, test } from "./fixtures";

test.describe("signed out", () => {
  test("serves the landing page at the root", async ({ page }) => {
    await page.goto("/");

    await expect(page).toHaveURL("/");
    await expect(
      page.getByRole("heading", {
        name: "Make bots on your PC and work together with them.",
        exact: true,
      }),
    ).toBeVisible();
    await expect(
      page
        .getByRole("main")
        .getByRole("link", { name: "Download", exact: true })
        .first(),
    ).toHaveAttribute("href", "/download");
  });

  // Nothing stored: the page takes the colour scheme the system asks for.
  for (const scheme of ["light", "dark"] as const) {
    test(`follows a ${scheme} system theme`, async ({ page }) => {
      await page.emulateMedia({ colorScheme: scheme });
      await page.goto("/");

      await expect(page.locator("html")).toHaveCSS("color-scheme", scheme);
    });
  }

  test("reaches the download page from the landing's button", async ({
    page,
  }) => {
    await page.goto("/");

    await page
      .getByRole("main")
      .getByRole("link", { name: "Download", exact: true })
      .first()
      .click();

    await expect(page).toHaveURL("/download");
    await expect(
      page.getByRole("heading", { name: "Download garam", exact: true }),
    ).toBeVisible();
  });

  test("reaches the login page from the landing page", async ({ page }) => {
    await page.goto("/");

    await page
      .getByRole("banner")
      .getByRole("link", { name: "Sign in" })
      .click();

    await expect(page).toHaveURL("/login");
    await expect(
      page.getByRole("heading", { name: "Sign in to garam", exact: true }),
    ).toBeVisible();
  });

  test("redirects a console page to the login page, carrying where it was going", async ({
    page,
  }) => {
    await page.goto("/console/orgs");

    // The console asks the issuer to sign it in, and the issuer, finding
    // no one signed in, sends the visitor here continuing to that
    // request, which carries where they were going (garam ADR-0340).
    await expect(page).toHaveURL(/\/login\?continue=/);
    const continueTo = new URL(page.url()).searchParams.get("continue") ?? "";
    expect(continueTo).toMatch(/^\/api\/oauth\/authorize\?/);
    expect(
      new URLSearchParams(continueTo.slice(continueTo.indexOf("?"))).get(
        "next",
      ),
    ).toBe("/console/orgs");
    await expect(
      page.getByRole("heading", { name: "Sign in to garam", exact: true }),
    ).toBeVisible();
  });

  test("offers no provider button when the backend registers none", async ({
    page,
  }) => {
    await page.goto("/login");

    // This stack sets no GOOGLE_CLIENT_ID
    // (`deploy/local/.env.example`), so `serve api` registers no
    // provider and `/auth/login/google` answers 404. The page asks
    // `/auth/providers` and offers what the backend answers with
    // (ADR-0010), so the button is absent here and the password form is
    // the way in.
    await expect(
      page.getByRole("heading", { name: "Sign in to garam", exact: true }),
    ).toBeVisible();
    await expect(page.getByLabel("Username")).toBeVisible();
    await expect(
      page.getByRole("button", { name: "Sign in with Google" }),
    ).toHaveCount(0);
  });

  test("answers both probes without a session", async ({ request }) => {
    // Published interface (ADR-0023): a scheduler holds no credential,
    // so this is the layer that proves no session is asked for.
    for (const path of ["/healthz", "/readyz"]) {
      const response = await request.get(path);

      expect(response.status(), path).toBe(200);
      expect(await response.text(), path).toBe("ok\n");
    }
  });

  test("serves the backend through the same-origin /api proxy", async ({
    request,
  }) => {
    // The proxy is what keeps the session cookie same-origin; a 401
    // from `/me` proves the rewrite reaches the real backend.
    const response = await request.get("/api/v1/me");

    expect(response.status()).toBe(401);
    expect(await response.json()).toMatchObject({ kind: "unauthenticated" });
  });
});
