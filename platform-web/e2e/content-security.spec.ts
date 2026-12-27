import { expectHydrated } from "./axe";
import { expect, SITE_URL, test } from "./fixtures";
import { makePage } from "./cowork";
import type { Seed } from "./seed";

// The policy itself is checked by `policy` in fixtures.ts, which fails
// any spec whose browser blocked something. These open the screens no
// other spec draws.

/** A one-pixel PNG. */
const PICTURE = Buffer.from(
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhWpjYgAAAABJRU5ErkJggg==",
  "base64",
);

/** Keeps `bytes` as a file of the Cowork, answering its page. */
async function makeFile(seed: Seed, name: string, bytes: Buffer) {
  const send = async (path: string, init: RequestInit) => {
    const answer = await fetch(
      `${process.env.GARAM_API_URL}/v1/orgs/${seed.orgSlug}/cowork/${path}`,
      {
        ...init,
        headers: {
          cookie: `garam_session=${seed.sessionToken}`,
          ...init.headers,
        },
      },
    );
    expect(answer.ok, `${path}: ${answer.status}`).toBe(true);
    return answer;
  };
  const upload = (await (
    await send("uploads", {
      method: "POST",
      headers: { "content-type": "application/json" },
      body: JSON.stringify({ name, size: bytes.length }),
    })
  ).json()) as { id: string };
  await send(`uploads/${upload.id}/parts/0`, {
    method: "PUT",
    headers: { "content-type": "application/octet-stream" },
    body: new Uint8Array(bytes),
  });
  const made = await send(`uploads/${upload.id}/finish`, { method: "POST" });
  return (await made.json()) as { id: string };
}

/** A PDF of one empty page. */
const DOCUMENT = Buffer.from(
  "%PDF-1.4\n1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj\n" +
    "2 0 obj<</Type/Pages/Kids[3 0 R]/Count 1>>endobj\n" +
    "3 0 obj<</Type/Page/Parent 2 0 R/MediaBox[0 0 100 100]>>endobj\n" +
    "trailer<</Root 1 0 R>>\n%%EOF",
);

for (const { name, bytes, drawn } of [
  { name: "dot.png", bytes: PICTURE, drawn: "main img" },
  { name: "blank.pdf", bytes: DOCUMENT, drawn: "main canvas" },
]) {
  test(`draws the file ${name}`, async ({ page, signedIn }) => {
    const file = await makeFile(signedIn, name, bytes);

    await page.goto(`/console/orgs/${signedIn.orgSlug}/cowork/${file.id}`);

    await expect(page.locator(drawn).first()).toBeVisible();
  });
}

test.describe("a canvas", () => {
  // The image is saved with its fonts whole: cutting them down to the
  // letters used evaluates a string as code, which the policy refuses, and
  // the editor then carries on without it.
  test.use({ expectedRefusal: /^Skipped glyph subsetting EvalError/ });

  test("a canvas is drawn on and saved as an image", async ({
    page,
    signedIn,
  }) => {
    // A headless browser cannot answer the file picker, so one that keeps the
    // name and size of what it is given stands in for it.
    await page.addInitScript(() => {
      const saved: { name: string; bytes: number }[] = [];
      Object.assign(window, {
        saved,
        showSaveFilePicker: async ({
          suggestedName,
        }: {
          suggestedName: string;
        }) => ({
          createWritable: async () => {
            let bytes = 0;
            return {
              write: async (blob: Blob) => {
                bytes += blob.size;
              },
              close: async () => {
                saved.push({ name: suggestedName, bytes });
              },
            };
          },
        }),
      });
    });
    await page.goto(`/console/orgs/${signedIn.orgSlug}/cowork`);
    await expectHydrated(page);
    await page.keyboard.press("Control+k");
    await page.getByRole("option", { name: "New canvas" }).click();
    await page.getByRole("button", { name: "Edit canvas" }).click();
    // Text, in the editor's own fonts and in one for Korean.
    await page.locator("canvas.interactive").click();
    await page.keyboard.press("t");
    await page.mouse.click(700, 400);
    await page.keyboard.type("Hello 안녕");
    await page.keyboard.press("Escape");

    await page.keyboard.press("Control+Shift+E");
    for (const [at, format] of ["PNG", "SVG"].entries()) {
      await page.getByRole("button", { name: `Export to ${format}` }).click();
      await expect
        .poll(() =>
          page.evaluate(
            (index) => (window as unknown as { saved: unknown[] }).saved[index],
            at,
          ),
        )
        .toMatchObject({
          name: expect.stringMatching(`.${format.toLowerCase()}$`),
        });
    }
  });
});

test("chat, skills and settings draw", async ({ page, signedIn }) => {
  for (const screen of ["chat", "skills", "settings"]) {
    await page.goto(`/console/orgs/${signedIn.orgSlug}/${screen}`);
    await expect(page.getByRole("main")).toBeVisible();
  }
});

test("a published page carries no script", async ({ page, signedIn }) => {
  const made = await makePage(signedIn, {
    title: "Out in the open",
    body: "Anyone with the link reads this.",
  });
  const sharing = `${process.env.GARAM_API_URL}/v1/orgs/${signedIn.orgSlug}/cowork/nodes/${made.id}`;
  const headers = { cookie: `garam_session=${signedIn.sessionToken}` };
  await fetch(`${sharing}/publication`, { method: "PUT", headers });
  const { publication } = (await (
    await fetch(`${sharing}/sharing`, { headers })
  ).json()) as { publication: { token: string } };

  const response = await page.goto(`/p/${publication.token}`);
  expect(response?.headers()["content-security-policy"]).toContain(
    "default-src 'none'",
  );
  await expect(page.getByRole("article")).toContainText("Anyone with the link");
  await expect(page.locator("script")).toHaveCount(0);
});

test("the sign-in draws", async ({ page }) => {
  await page.goto(`${SITE_URL}/login`);
  await expect(page.getByRole("main")).toBeVisible();
});

test("another page cannot frame the console", async ({ page, signedIn }) => {
  const address = new URL(
    `/console/orgs/${signedIn.orgSlug}/settings`,
    process.env.GARAM_E2E_BASE_URL ?? "http://console.garam.localhost:3000",
  ).href;
  // A page of somebody else's, which says nothing of what it may frame.
  await page.route("http://elsewhere.localhost/", (route) =>
    route.fulfill({
      contentType: "text/html",
      body: `<!doctype html><iframe src="${address}"></iframe>`,
    }),
  );
  await page.goto("http://elsewhere.localhost/");

  // What a browser shows in a frame it was refused.
  await expect
    .poll(() => page.frames().at(-1)?.url())
    .toBe("chrome-error://chromewebdata/");
});
