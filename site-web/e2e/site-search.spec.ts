import { expect, test } from "@playwright/test";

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
  }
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
