import type { Metadata } from "next";
import { redirect } from "next/navigation";

import { pageMetadata } from "@/lib/page-metadata";

import { PrivacyEdition } from "../_components/edition-page";
import { upcomingEditions } from "../_components/editions";

export const metadata: Metadata = pageMetadata({
  path: "/privacy/upcoming",
  locale: "en",
  title: "Privacy (upcoming) — garam",
  description: "What garam keeps about you, why, and how it is deleted.",
});

export const dynamic = "force-dynamic";

/** The next text to take effect, while there is one. */
export default function PrivacyUpcomingPage() {
  const [next] = upcomingEditions();
  if (!next) redirect("/privacy");
  return <PrivacyEdition day={next} lang="en" at="/upcoming" />;
}
