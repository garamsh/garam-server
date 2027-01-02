import type { Metadata } from "next";

import { pageMetadata } from "@/lib/page-metadata";

import { PrivacyEdition } from "../../_components/edition-page";

export const metadata: Metadata = pageMetadata({
  path: "/privacy/ko/2027-01-09",
  locale: "ko",
  title: "개인정보 처리방침 (2027-01-09) — garam",
  description: "garam이 무엇을 왜 두고 어떻게 지우는지 적습니다.",
});

export const dynamic = "force-dynamic";

/** The text of 2027-01-09, at an address that stays. */
export default function PrivacyKo20270109Page() {
  return <PrivacyEdition day="2027-01-09" lang="ko" at="/2027-01-09" />;
}
