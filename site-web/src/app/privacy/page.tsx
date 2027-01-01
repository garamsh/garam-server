import type { Metadata } from "next";

import { pageMetadata } from "@/lib/page-metadata";

import { editionInUse } from "./_components/editions";
import { PrivacyEdition } from "./_components/edition-page";

export const metadata: Metadata = pageMetadata({
  path: "/privacy",
  locale: "en",
  title: "Privacy — garam",
  description: "What garam keeps about you, why, and how it is deleted.",
});

export const dynamic = "force-dynamic";

/** The text in use on the day of the request. */
export default function PrivacyPage() {
  return <PrivacyEdition day={editionInUse()} lang="en" at="" />;
}
