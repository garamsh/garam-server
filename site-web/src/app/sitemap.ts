import type { MetadataRoute } from "next";

import { env } from "@/env";

import { inEffect } from "./_components/legal-edition";

// Read when a request arrives: the image is built without the address,
// and which version of a legal page redirects depends on the day.
export const dynamic = "force-dynamic";

/**
 * The pages a visitor reads signed out, which is every page the build
 * found (next.config.ts). `/upcoming` redirects once the new legal
 * texts are in effect and `/previous` until then, so one of the two is
 * left out.
 */
export default function sitemap(): MetadataRoute.Sitemap {
  const redirected = inEffect() ? "/upcoming" : "/previous";
  return (JSON.parse(process.env.PUBLIC_PAGES ?? "[]") as string[])
    .filter((page) => !page.endsWith(redirected))
    .map((page) => ({ url: new URL(page, env.GARAM_SITE_URL).href }));
}
