import type { Metadata } from "next";
import { redirect } from "next/navigation";

import { pageMetadata } from "@/lib/page-metadata";

import { inEffect } from "../../_components/legal-edition";
import { OldPrivacy } from "../_components/old-en";

export const metadata: Metadata = pageMetadata({
  path: "/privacy/previous",
  locale: "en",
  title: "Privacy (previous version) — garam",
  description: "What garam keeps about you, why, and how it is deleted.",
  languages: { en: "/privacy/previous", ko: "/privacy/ko/previous" },
});

export const dynamic = "force-dynamic";

/** The old text once the new one is in effect; before that it is at the page's own address. */
export default function PrivacyPreviousPage() {
  if (!inEffect()) redirect("/privacy");
  return <OldPrivacy at="/previous" />;
}
