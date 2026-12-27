import type { MetadataRoute } from "next";

import { env } from "@/env";

// Read when a request arrives: the image is built without the address.
export const dynamic = "force-dynamic";

/** Every page of the site may be crawled; `sitemap.xml` names them. */
export default function robots(): MetadataRoute.Robots {
  return {
    rules: { userAgent: "*", allow: "/" },
    sitemap: new URL("/sitemap.xml", env.GARAM_SITE_URL).href,
  };
}
