import { createHash } from "node:crypto";
import { mkdtempSync, readdirSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

import { afterAll, beforeAll, expect, test } from "vitest";

// @ts-expect-error: the build is a script of plain JavaScript.
import { buildInto } from "../build/build.mjs";

const scratch = mkdtempSync(join(tmpdir(), "chat-web-test-"));
const first = join(scratch, "first");
const second = join(scratch, "second");

beforeAll(async () => {
  await buildInto(first);
  await buildInto(second);
}, 120_000);

afterAll(() => rmSync(scratch, { recursive: true, force: true }));

const files = (dir: string) =>
  (readdirSync(dir, { recursive: true }) as string[])
    .filter((name) => name.includes("."))
    .sort();

test("the page names every script and style with the hash of its bytes", () => {
  const page = readFileSync(join(first, "index.html"), "utf8");
  const tags = [...page.matchAll(/<(script|link)\b[^>]*>/g)].map((m) => m[0]);
  expect(tags).toHaveLength(2);
  for (const tag of tags) {
    const path = /(?:src|href)="([^"]*)"/.exec(tag)?.[1] ?? "";
    expect(path).toMatch(/^\/assets\//);
    const hash = createHash("sha384").update(readFileSync(join(first, path)));
    expect(tag).toContain(`integrity="sha384-${hash.digest("base64")}"`);
  }
});

test("the page carries no script or style of its own", () => {
  const page = readFileSync(join(first, "index.html"), "utf8");
  expect(page).not.toMatch(/<style|\sstyle=|\son[a-z]+=/i);
  expect(page).toMatch(/<script[^>]*><\/script>/);
});

test("the page is titled with the name in lower case", () => {
  const page = readFileSync(join(first, "index.html"), "utf8");
  expect(page).toContain("<title>garam</title>");
});

test("the build is one script, one style, the page and its fonts", () => {
  // Sorted without the hashes, which order the names as they fall.
  expect(
    files(first)
      .filter((name) => !/^(assets\/fonts|licenses)\//.test(name))
      .filter((name) => !name.endsWith(".webp"))
      .map((name) => name.replace(/-\w+\./, "."))
      .sort(),
  ).toEqual(["assets/app.css", "assets/app.js", "index.html"]);
});

test("the style asks for nothing the policy refuses", () => {
  const css = files(first).find((name) => name.endsWith(".css"))!;
  expect(readFileSync(join(first, css), "utf8")).not.toMatch(
    /url\(\s*["']?(?:data:|https?:|\/\/)|@import/,
  );
});

test("every font the style asks for is served by the build", () => {
  const css = files(first).find((name) => name.endsWith(".css"))!;
  const style = readFileSync(join(first, css), "utf8");
  const asked = [...style.matchAll(/url\(([^)]*)\)/g)].map((m) => m[1]);
  expect(asked.length).toBeGreaterThan(0);
  const built = new Set(files(first).map((name) => `/${name}`));
  expect(asked.filter((url) => !built.has(url))).toEqual([]);
});

test("every picture the script shows is served by the build", () => {
  const js = files(first).find((name) => name.endsWith(".js"))!;
  const script = readFileSync(join(first, js), "utf8");
  const asked = [...script.matchAll(/"(\/assets\/[^"]+\.webp)"/g)].map(
    (m) => m[1],
  );
  expect(asked.length).toBeGreaterThan(0);
  const built = new Set(files(first).map((name) => `/${name}`));
  expect(asked.filter((url) => !built.has(url))).toEqual([]);
});

test("the licences of the code and the font go with the build", () => {
  const read = (name: string) =>
    readFileSync(join(first, "licenses", name), "utf8");
  expect(read("qrcode-generator.txt")).toContain("Kazuhiko Arase");
  expect(read("qrcode-generator.txt")).toContain("Permission is hereby");
  expect(read("pretendard.txt")).toContain("SIL OPEN FONT LICENSE");
});

// The fonts are megabytes, which comparing byte by byte takes seconds
// over: their hashes are compared.
test("two builds of the same sources are the same bytes", () => {
  const hashes = (dir: string) =>
    files(dir).map((name) => [
      name,
      createHash("sha256")
        .update(readFileSync(join(dir, name)))
        .digest("hex"),
    ]);
  expect(hashes(second)).toEqual(hashes(first));
}, 60_000);
