import type { Page } from "@playwright/test";

import { expect, test } from "./fixtures";
import { loadWhole } from "./load";

/**
 * A page whose one part is still hidden at its load, and moved a second
 * on.
 */
async function streamLate(page: Page) {
  await page.route("**/streamed-late", (route) =>
    route.fulfill({
      contentType: "text/html",
      body: `<main id="place"></main><div hidden id="S:0"><p>Arrived</p></div>
<script>setTimeout(() => {
  place.append(...document.getElementById("S:0").children);
}, 1000)</script>`,
    }),
  );
}

test("a load and a reload wait until streamed parts are in place", async ({
  page,
}) => {
  await streamLate(page);

  await page.goto("/streamed-late");
  expect(await page.locator("#place p").count()).toBe(1);

  await page.reload();
  expect(await page.locator("#place p").count()).toBe(1);
});

test("a load the browser dropped a script of is made again", async ({
  page,
}) => {
  let asked = 0;
  await page.route("**/dropped.js", (route) =>
    ++asked === 1
      ? route.abort("internetdisconnected")
      : route.fulfill({
          contentType: "text/javascript",
          body: "window.ran = 1",
        }),
  );
  await page.route("**/dropped-once", (route) =>
    route.fulfill({
      contentType: "text/html",
      body: `<script src="/dropped.js"></script>`,
    }),
  );

  // A route cannot drop a request as a change of network does, so this
  // names the error it can.
  await loadWhole(
    page,
    () => page.goto("/dropped-once"),
    "net::ERR_INTERNET_DISCONNECTED",
  );

  expect(asked).toBe(2);
  expect(await page.evaluate("window.ran")).toBe(1);
});
