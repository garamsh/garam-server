import type { Page } from "@playwright/test";

import { expectHydrated } from "./axe";
import { expect, test } from "./fixtures";
import { seedPlacedBot, type Seed } from "./seed";

/** A chat with a bot the reader may write to, and its message box. */
async function openChat(page: Page, seed: Seed) {
  const bot = await seedPlacedBot(seed);
  await page.goto(
    `/console/orgs/${seed.orgSlug}/chat?with=${encodeURIComponent(bot)}`,
  );
  await expectHydrated(page);
  return page.locator('textarea[name="body"]');
}

/** How often a Server Action carrying `written` is sent. */
function countSends(page: Page, written: string) {
  const seen = { sent: 0 };
  page.on("request", (request) => {
    if (!request.headers()["next-action"]) return;
    if (request.postData()?.includes(written)) seen.sent += 1;
  });
  return seen;
}

test.describe("a connection lost while a message is sent", () => {
  test("keeps the screen, and takes a message that arrived as sent", async ({
    page,
    signedIn,
  }) => {
    const written = "cut part way through the answer";
    // The server's own answer, broken after its first bytes, as a change
    // of network breaks it.
    await page.addInitScript((marker) => {
      const send = window.fetch.bind(window);
      window.fetch = async (input, init) => {
        const answer = await send(input, init);
        const body = init?.body;
        if (!(body instanceof FormData)) return answer;
        if (![...body.values()].includes(marker)) return answer;
        const bytes = new Uint8Array(await answer.arrayBuffer());
        const cut = new ReadableStream({
          start(controller) {
            controller.enqueue(bytes.slice(0, bytes.length / 2));
          },
          pull(controller) {
            controller.error(new TypeError("network error"));
          },
        });
        return new Response(cut, answer);
      };
    }, written);
    const box = await openChat(page, signedIn);
    const seen = countSends(page, written);

    await box.fill(written);
    await box.press("Enter");

    await expect(
      page.getByRole("log", { name: "Messages" }).getByText(written),
    ).toBeVisible();
    await expect(box).toHaveValue("");
    await expect(page.getByText("Not confirmed as sent")).toHaveCount(0);
    expect(seen.sent).toBe(1);
  });

  test("keeps a message that never arrived until it is sent again", async ({
    page,
    signedIn,
  }) => {
    const written = "lost before it arrived";
    const box = await openChat(page, signedIn);
    let lose = true;
    await page.route("**/*", async (route) => {
      if (!lose || !route.request().postData()?.includes(written)) {
        return route.fallback();
      }
      lose = false;
      await route.abort("internetdisconnected");
    });
    const seen = countSends(page, written);

    await box.fill(written);
    await box.press("Enter");

    await expect(page.getByText("Not confirmed as sent")).toBeVisible();
    await expect(box).toHaveValue("");
    expect(seen.sent).toBe(1);

    await page.getByRole("button", { name: "Send again" }).click();

    await expect(page.getByText("Not confirmed as sent")).toHaveCount(0);
    await expect(
      page.getByRole("log", { name: "Messages" }).getByText(written),
    ).toBeVisible();
    expect(seen.sent).toBe(2);
  });
});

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
