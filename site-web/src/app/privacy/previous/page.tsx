import type { Metadata } from "next";
import { redirect } from "next/navigation";

import { pageMetadata } from "@/lib/page-metadata";

import { PrivacyEdition } from "../_components/edition-page";
import { previousEdition } from "../_components/editions";

export const metadata: Metadata = pageMetadata({
  path: "/privacy/previous",
  locale: "en",
  title: "Privacy (previous version) — garam",
  description: "What garam keeps about you, why, and how it is deleted.",
});

export const dynamic = "force-dynamic";

/** The text that was in use before the one in use. */
export default function PrivacyPreviousPage() {
  const day = previousEdition();
  if (!day) redirect("/privacy");
  return <PrivacyEdition day={day} lang="en" at="/previous" />;
}
