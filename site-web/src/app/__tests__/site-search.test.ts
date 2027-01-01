import { readdirSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

import type { Metadata } from "next";
import { NextRequest } from "next/server";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import robots from "@/app/robots";
import sitemap from "@/app/sitemap";
import { env } from "@/env";
import { LOCALE_HEADER } from "@/lib/locale";
import { proxy } from "@/proxy";
import { requestHeaders } from "@/testing/setup";

import nextConfig from "../../../next.config";

// What a search engine and a link preview read of the site. `env` falls
// back to the development origin outside production.
const ORIGIN = "http://garam.localhost:3001";
const APP = fileURLToPath(new URL("..", import.meta.url));
const PUBLIC = fileURLToPath(new URL("../../../public", import.meta.url));

/** Every page of the tree with its address, read apart from the build's. */
const EVERY_PAGE = readdirSync(APP, { recursive: true, encoding: "utf8" })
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

// The pages of one browser's sign-in, which are nobody else's to find.
const OWN = ["/register/finish", "/sign-in-methods"];
const PAGES = EVERY_PAGE.filter(({ route }) => !OWN.includes(route));

async function metadataOf(file: string): Promise<Metadata> {
  const page = (await import(/* @vite-ignore */ file)) as {
    metadata?: Metadata;
    generateMetadata?: (props: unknown) => Promise<Metadata>;
  };
  return page.metadata ?? (await page.generateMetadata!({}));
}

// The addresses that have no page file: the proxy answers them.
const LANGUAGE_ADDRESSES = ["/en", "/ko", "/en/download", "/ko/download"];

/** What a request for an address is served: its head and its language. */
async function served(address: string, acceptLanguage: string) {
  const response = proxy(
    new NextRequest(new URL(address, ORIGIN), {
      headers: { "accept-language": acceptLanguage },
    }),
  );
  // The headers the proxy passes on are the ones the page reads.
  for (const name of [...requestHeaders.keys()]) requestHeaders.delete(name);
  for (const [name, value] of response.headers) {
    const passed = name.replace("x-middleware-request-", "");
    if (passed !== name) requestHeaders.set(passed, value);
  }
  const rewrites = await nextConfig.rewrites!();
  const route =
    (rewrites as { source: string; destination: string }[]).find(
      ({ source }) => source === address,
    )?.destination ?? address;
  const page = PAGES.find((known) => known.route === route);
  if (!page) throw new Error(`no page answers ${address}`);
  return {
    metadata: await metadataOf(page.file),
    lang: requestHeaders.get(LOCALE_HEADER),
  };
}

beforeEach(() => {
  process.env.PUBLIC_PAGES = nextConfig.env!.PUBLIC_PAGES;
  env.GARAM_HELP_PAGE = true;
});
afterEach(() => {
  delete process.env.PUBLIC_PAGES;
  env.GARAM_HELP_PAGE = false;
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

describe("the head of a page of one browser's sign-in", () => {
  it.each(EVERY_PAGE.filter(({ route }) => OWN.includes(route)))(
    "$route asks to be left out of a search",
    async ({ file }) => {
      const metadata = await metadataOf(file);

      expect(metadata.title).toBeTruthy();
      expect(metadata.robots).toEqual({ index: false });
    },
  );
});

describe("hreflang", () => {
  const addresses = [...PAGES.map(({ route }) => route), ...LANGUAGE_ADDRESSES];
  const UNSPLIT = ["/login", "/register", "/abuse"];

  it.each(["en-US", "ko-KR"])(
    "agrees across every public page for a %s browser",
    async (acceptLanguage) => {
      const heads = new Map<string, Awaited<ReturnType<typeof served>>>();
      for (const address of addresses) {
        heads.set(address, await served(address, acceptLanguage));
      }

      for (const [address, { metadata }] of heads) {
        expect(metadata.alternates?.canonical, address).toBe(address);
        const languages = metadata.alternates?.languages as
          Record<string, string> | undefined;
        if (UNSPLIT.includes(address)) {
          expect(languages, address).toBeUndefined();
          continue;
        }
        expect(Object.keys(languages!), address).toEqual([
          "en",
          "ko",
          "x-default",
        ]);
        expect(Object.values(languages!), address).toContain(address);
        // Every address named is served and names the same three back.
        for (const other of Object.values(languages!)) {
          expect(
            heads.get(other)?.metadata.alternates?.languages,
            `${address} names ${other}`,
          ).toEqual(languages);
        }
        // What an address is named for is the language it is served in,
        // whatever the browser asks for.
        for (const locale of ["en", "ko"]) {
          expect(heads.get(languages![locale]!)?.lang).toBe(locale);
        }
        // The address for no language follows the browser; the privacy
        // page, the terms and the help page have none, so theirs is
        // English.
        const fallback = /^\/(privacy|terms|help)/.test(address)
          ? languages!.en
          : address.replace(/^\/(en|ko)(?=\/|$)/, "") || "/";
        expect(languages!["x-default"], address).toBe(fallback);
      }
    },
  );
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
      [...PAGES.map(({ route }) => route), ...LANGUAGE_ADDRESSES]
        .filter((route) => !route.endsWith(redirected))
        .map(at)
        .sort(),
    );
    expect(urls()).toContain(at("/download"));
  });

  it("lists both other versions while the privacy page has them", () => {
    vi.useFakeTimers({ now: new Date("2027-01-05T12:00:00+09:00") });

    expect(urls()).toContain(at("/privacy/upcoming"));
    expect(urls()).toContain(at("/privacy/previous"));
    expect(urls()).not.toContain(at("/terms/upcoming"));
  });

  it("leaves the help page out where it is not served", () => {
    env.GARAM_HELP_PAGE = false;

    expect(urls()).not.toContain(at("/help"));
    expect(urls()).not.toContain(at("/help/ko"));
    expect(urls()).toContain(at("/terms"));
  });

  it("names each entry's languages as its page does", async () => {
    for (const { url, alternates } of sitemap()) {
      const address = new URL(url).pathname;
      const { metadata } = await served(address, "en-US");
      const named = metadata.alternates?.languages as
        Record<string, string> | undefined;

      expect(alternates?.languages, address).toEqual(
        named &&
          Object.fromEntries(
            Object.entries(named).map(([key, path]) => [key, at(path)]),
          ),
      );
    }
  });
});
