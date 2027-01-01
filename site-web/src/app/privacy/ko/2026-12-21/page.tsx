import type { Metadata } from "next";

import { pageMetadata } from "@/lib/page-metadata";

import { PrivacyEdition } from "../../_components/edition-page";

export const metadata: Metadata = pageMetadata({
  path: "/privacy/ko/2026-12-21",
  locale: "ko",
  title: "개인정보 처리방침 (2026-12-21) — garam",
  description: "garam이 무엇을 왜 두고 어떻게 지우는지 적습니다.",
});

export const dynamic = "force-dynamic";

/** The text of 2026-12-21, at an address that stays. */
export default function PrivacyKo20261221Page() {
  return <PrivacyEdition day="2026-12-21" lang="ko" at="/2026-12-21" />;
}
