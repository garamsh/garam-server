import type { Browser, Page } from "@playwright/test";

import { expect, holdSession, test } from "./fixtures";
import { seedMember, seedSignedInOrg } from "./seed";

const PROFILE = "/console/settings/profile";
const UNOPENED =
  "The photo could not be opened. Choose a JPG, PNG or WebP file of 10 MB or less.";

// A picture wider than it is high, drawn by the browser under test.
async function picture(page: Page): Promise<Buffer> {
  const url = await page.evaluate(() => {
    const canvas = document.createElement("canvas");
    canvas.width = 640;
    canvas.height = 400;
    const context = canvas.getContext("2d")!;
    context.fillStyle = "#2563eb";
    context.fillRect(0, 0, 640, 400);
    return canvas.toDataURL("image/png");
  });
  return Buffer.from(url.slice(url.indexOf(",") + 1), "base64");
}

const choose = (page: Page, name: string, mimeType: string, buffer: Buffer) =>
  page.getByTestId("photo-file").setInputFiles({ name, mimeType, buffer });

// The person's mark on their profile, and the picture it draws.
const mark = (page: Page) =>
  page.getByRole("button", { name: "Profile photo" });

// What the server answers the holder of `session` at `address`.
async function answered(
  browser: Browser,
  baseURL: string | undefined,
  session: string,
  address: string,
) {
  const context = await browser.newContext();
  await holdSession(context, baseURL, session);
  const page = await context.newPage();
  const response = (await page.goto(new URL(address, baseURL).href))!;
  const answer = {
    status: response.status(),
    type: response.headers()["content-type"],
  };
  await context.close();
  return answer;
}

test.describe("profile photo", () => {
  test("is kept, shown to the organization alone, and taken away", async ({
    page,
    browser,
    baseURL,
    signedIn,
  }) => {
    const colleague = await seedMember(signedIn);
    const outsider = await seedSignedInOrg();

    await page.goto(PROFILE);
    await expect(mark(page).locator("img")).toHaveCount(0);

    await choose(page, "me.png", "image/png", await picture(page));
    await page
      .getByRole("dialog", { name: "Profile photo" })
      .getByRole("button", { name: "Save" })
      .click();
    const shown = mark(page).locator("img");
    await expect(shown).toHaveAttribute("src", /^\/api\/v1\/photos\//);

    await page.reload();
    // The square the browser cut and the server kept.
    await expect(shown).toHaveJSProperty("naturalWidth", 512);
    await expect(shown).toHaveJSProperty("naturalHeight", 512);
    const address = (await shown.getAttribute("src"))!;

    expect(
      await answered(browser, baseURL, colleague.sessionToken, address),
    ).toEqual({ status: 200, type: "image/jpeg" });
    expect(
      (await answered(browser, baseURL, outsider.sessionToken, address)).status,
    ).toBe(404);

    await mark(page).click();
    await page.getByRole("menuitem", { name: "Remove photo" }).click();
    await expect(shown).toHaveCount(0);

    await page.reload();
    // The initials again.
    await expect(mark(page).locator("img")).toHaveCount(0);
    await expect(mark(page)).toHaveText(/\S/);
    expect(
      (await answered(browser, baseURL, colleague.sessionToken, address))
        .status,
    ).toBe(404);
  });

  test("says why a file that is no picture, or too large, is not taken", async ({
    page,
    signedIn,
  }) => {
    void signedIn;
    await page.goto(PROFILE);
    const notice = page.getByRole("alert").filter({ hasText: UNOPENED });
    const files: [string, string, Buffer][] = [
      ["notes.txt", "text/plain", Buffer.from("no picture")],
      ["broken.png", "image/png", Buffer.from("no picture")],
      ["large.png", "image/png", Buffer.alloc(10 * 1024 * 1024 + 1)],
    ];
    for (const file of files) {
      await choose(page, ...file);
      await expect(notice).toBeVisible();
      await expect(page.getByRole("dialog")).toHaveCount(0);
      await notice.getByRole("button", { name: "Cancel" }).click();
      await expect(notice).toHaveCount(0);
    }
  });
});
