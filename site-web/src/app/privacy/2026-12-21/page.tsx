import type { Metadata } from "next";

import { pageMetadata } from "@/lib/page-metadata";

import { FirstPrivacy } from "../_components/first-en";

export const metadata: Metadata = pageMetadata({
  path: "/privacy/2026-12-21",
  locale: "en",
  title: "Privacy (2026-12-21) — garam",
  description: "What garam keeps about you, why, and how it is deleted.",
});

export default function Privacy20261221Page() {
  return <FirstPrivacy />;
}
