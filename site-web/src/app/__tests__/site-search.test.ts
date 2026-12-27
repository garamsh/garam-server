import { readdirSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

import type { Metadata } from "next";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import robots from "@/app/robots";
import sitemap from "@/app/sitemap";
import { requestHeaders } from "@/testing/setup";

import nextConfig from "../../../next.config";

// What a search engine and a link preview read of the site. `env` falls
// back to the development origin outside production.
const ORIGIN = "http://garam.localhost:3001";
const APP = fileURLToPath(new URL("..", import.meta.url));
const PUBLIC = fileURLToPath(new URL("../../../public", import.meta.url));

/** Every page of the tree with its address, read apart from the build's. */
const PAGES = readdirSync(APP, { recursive: true, encoding: "utf8" })
  .filter((file) => path.basename(file) === "page.tsx")
  .map((file) => ({
    file: path.join(APP, file),
    route:
      "/" +
      file
        .split(path.sep)
        .slice(0, -1)
        .filter((segment) => !segment.startsWith("("))
        .join("/"),
  }));

async function metadataOf(file: string): Promise<Metadata> {
  const page = (await import(/* @vite-ignore */ file)) as {
    metadata?: Metadata;
    generateMetadata?: (props: unknown) => Promise<Metadata>;
  };
  return page.metadata ?? (await page.generateMetadata!({}));
}

beforeEach(() => {
  process.env.PUBLIC_PAGES = nextConfig.env!.PUBLIC_PAGES;
});
afterEach(() => {
  delete process.env.PUBLIC_PAGES;
  vi.useRealTimers();
});

describe("the head of a public page", () => {
  it.each(PAGES)(
    "$route names its own address, a title, a description and a picture",
    async ({ file, route }) => {
      const metadata = await metadataOf(file);

      expect(metadata.alternates?.canonical).toBe(route);
      expect(metadata.title).toBeTruthy();
      expect(metadata.description).toBeTruthy();
      expect(metadata.openGraph).toMatchObject({
        url: route,
        title: metadata.title,
        description: metadata.description,
      });
      const [image] = [metadata.openGraph!.images].flat() as { url: string }[];
      expect(readdirSync(PUBLIC)).toContain(image.url.slice(1));
    },
  );

  it.each(PAGES.filter(({ route }) => /^\/(privacy|terms)/.test(route)))(
    "$route names each language's address, its own among them",
    async ({ file, route }) => {
      const { languages } = (await metadataOf(file)).alternates!;

      expect(Object.keys(languages!)).toEqual(["en", "ko"]);
      expect(Object.values(languages!)).toContain(route);
    },
  );

  it("is worded and pictured in Korean for a browser that asks for Korean", async () => {
    requestHeaders.set("accept-language", "ko-KR");
    const { description, openGraph } = await metadataOf(
      path.join(APP, "(marketing)/page.tsx"),
    );

    expect(description).toBe("PC에서 봇을 만들고, 봇과 함께 일하세요.");
    expect(openGraph).toMatchObject({
      locale: "ko_KR",
      images: [{ url: "/og-ko.png" }],
    });
  });
});

describe("robots.txt", () => {
  it("lets every page be crawled and names the sitemap", () => {
    expect(robots()).toEqual({
      rules: { userAgent: "*", allow: "/" },
      sitemap: `${ORIGIN}/sitemap.xml`,
    });
  });
});

describe("sitemap.xml", () => {
  const urls = () => sitemap().map(({ url }) => url);
  const at = (route: string) => new URL(route, ORIGIN).href;

  // The two sides of the day the new legal texts take effect, before
  // and after any date they could be given.
  it.each([
    ["2000-01-01", "/previous"],
    ["2999-01-01", "/upcoming"],
  ])("lists every page but those that redirect on %s", (day, redirected) => {
    vi.useFakeTimers({ now: new Date(day) });

    expect(urls().sort()).toEqual(
      PAGES.filter(({ route }) => !route.endsWith(redirected))
        .map(({ route }) => at(route))
        .sort(),
    );
    expect(urls()).toContain(at("/download"));
  });
});
