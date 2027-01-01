import type { Metadata } from "next";

import { pageMetadata } from "@/lib/page-metadata";

import { PrivacyEdition } from "../_components/edition-page";

export const metadata: Metadata = pageMetadata({
  path: "/privacy/2027-01-04",
  locale: "en",
  title: "Privacy (2027-01-04) — garam",
  description: "What garam keeps about you, why, and how it is deleted.",
});

export const dynamic = "force-dynamic";

/** The text of 2027-01-04, at an address that stays. */
export default function Privacy20270104Page() {
  return <PrivacyEdition day="2027-01-04" lang="en" at="/2027-01-04" />;
}
