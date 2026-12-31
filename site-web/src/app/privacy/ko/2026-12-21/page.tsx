import type { Metadata } from "next";

import { pageMetadata } from "@/lib/page-metadata";

import { FirstPrivacyKo } from "../../_components/first-ko";

export const metadata: Metadata = pageMetadata({
  path: "/privacy/ko/2026-12-21",
  locale: "ko",
  title: "개인정보 처리방침 (2026-12-21) — garam",
  description: "garam이 무엇을 왜 두고 어떻게 지우는지 적습니다.",
});

export default function Privacy20261221KoPage() {
  return <FirstPrivacyKo />;
}
