import { expectHydrated } from "./axe";
import { expect, test } from "./fixtures";

test("a screen whose connection is lost while it opens says so, and opens once the connection is back", async ({
  page,
  signedIn,
}) => {
  const people = `/console/orgs/${signedIn.orgSlug}/members`;
  // The server's own answers to the opening of one screen, each broken
  // just before its end, as a change of network breaks them, and a browser
  // that knows it is offline from the first on. The link reads the screen
  // once as the pointer comes and may read it again as it is clicked.
  await page.addInitScript((path) => {
    let connected = true;
    let back = false;
    Object.defineProperty(Navigator.prototype, "onLine", {
      get: () => connected,
    });
    window.addEventListener("online", () => (connected = back = true), true);
    const send = window.fetch.bind(window);
    window.fetch = async (input, init) => {
      const answer = await send(input, init);
      const asked = new URL(answer.url);
      const headers = new Headers(init?.headers);
      if (
        back ||
        asked.pathname !== path ||
        !headers.has("rsc") ||
        headers.has("next-router-prefetch")
      ) {
        return answer;
      }
      connected = false;
      const bytes = new Uint8Array(await answer.arrayBuffer());
      const cut = new ReadableStream({
        start(controller) {
          controller.enqueue(bytes.slice(0, bytes.length * 0.8));
        },
        pull(controller) {
          controller.error(new TypeError("network error"));
        },
      });
      const broken = new Response(cut, answer);
      Object.defineProperty(broken, "url", { value: answer.url });
      return broken;
    };
  }, people);
  await page.goto(`/console/orgs/${signedIn.orgSlug}/settings`);
  await expectHydrated(page);

  await page
    .getByRole("navigation", { name: "Console" })
    .locator(`a[href="${people}"]`)
    .click();

  await expect(
    page.getByRole("alert").filter({ hasText: "The connection was lost" }),
  ).toBeVisible();

  await page.evaluate(() => window.dispatchEvent(new Event("online")));

  await expect(page.getByRole("table", { name: "Members" })).toBeVisible();
  await expect(page.getByText("The connection was lost")).toHaveCount(0);
});
