import { expect, test } from "./fixtures";

// What a crawler is answered by the two built apps, over HTTP.
const CONSOLE_URL =
  process.env.GARAM_E2E_CONSOLE_URL ?? "http://console.garam.localhost:3000";

test("serves robots.txt and a sitemap whose pages answer as themselves", async ({
  request,
  baseURL,
}) => {
  const robots = await request.get("/robots.txt");
  expect(robots.status()).toBe(200);
  expect(await robots.text()).toContain(`Sitemap: ${baseURL}/sitemap.xml`);

  const sitemap = await request.get("/sitemap.xml");
  expect(sitemap.status()).toBe(200);
  const urls = [...(await sitemap.text()).matchAll(/<loc>(.*?)<\/loc>/g)].map(
    ([, url]) => url,
  );
  expect(urls).toContain(`${baseURL}/download`);

  for (const url of urls) {
    const page = await request.get(url, { maxRedirects: 0 });
    expect(page.status(), url).toBe(200);
    const html = await page.text();
    // Next.js writes the root's address without its closing slash.
    const address = url === `${baseURL}/` ? baseURL : url;
    expect(html, url).toContain(`<link rel="canonical" href="${address}"`);
    expect(html, url).toMatch(/property="og:image" content="[^"]+\/og-/);
    expect(html, url).not.toContain("noindex");
    const language = /\/(en|ko)(\/|$)/.exec(new URL(url).pathname)?.[1];
    if (language) expect(html, url).toContain(`<html lang="${language}"`);
  }
  expect(urls).toContain(`${baseURL}/ko/download`);
});

test("changes language by one link and keeps it from page to page", async ({
  page,
}) => {
  await page.goto("/download");
  await page.getByRole("link", { name: "한국어" }).click();
  await expect(page).toHaveURL(/\/ko\/download$/);
  await expect(page.locator("html")).toHaveAttribute("lang", "ko");

  // A navigation inside the app keeps the header, so the switch still
  // has to name the page arrived at.
  await page.getByRole("banner").getByRole("link", { name: "GARAM" }).click();
  await expect(page).toHaveURL(/\/ko$/);
  await expect(page.getByRole("link", { name: "English" })).toHaveAttribute(
    "href",
    "/en",
  );
  await page
    .getByRole("banner")
    .getByRole("link", { name: "내려받기" })
    .click();
  await expect(page).toHaveURL(/\/ko\/download$/);
  await expect(page.getByRole("link", { name: "English" })).toHaveAttribute(
    "href",
    "/en/download",
  );
});

test("serves the share picture", async ({ request }) => {
  for (const file of ["/og-en.png", "/og-ko.png"]) {
    const picture = await request.get(file);
    expect(picture.headers()["content-type"]).toBe("image/png");
  }
});

test("keeps the console out of search by its header alone", async ({
  request,
}) => {
  for (const path of ["/", "/console", "/p/unknown", "/healthz"]) {
    const answer = await request.get(CONSOLE_URL + path, { maxRedirects: 0 });
    expect(answer.headers()["x-robots-tag"], path).toBe("noindex");
  }
  const robots = await request.get(`${CONSOLE_URL}/robots.txt`);
  expect(robots.status()).toBe(404);
});
