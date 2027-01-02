import type { Metadata } from "next";

import { pageMetadata } from "@/lib/page-metadata";

import { PrivacyEdition } from "../_components/edition-page";

export const metadata: Metadata = pageMetadata({
  path: "/privacy/2027-01-09",
  locale: "en",
  title: "Privacy (2027-01-09) — garam",
  description: "What garam keeps about you, why, and how it is deleted.",
});

export const dynamic = "force-dynamic";

/** The text of 2027-01-09, at an address that stays. */
export default function Privacy20270109Page() {
  return <PrivacyEdition day="2027-01-09" lang="en" at="/2027-01-09" />;
}
