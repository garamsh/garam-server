import type { Metadata } from "next";

import { pageMetadata } from "@/lib/page-metadata";

import { PRIVACY_EFFECTIVE_DATE } from "../../_components/legal-dates";
import { inEffect } from "../../_components/legal-edition";
import { NewPrivacyKo } from "../_components/new-ko";
import { OldPrivacyKo } from "../_components/old-ko";

export const metadata: Metadata = pageMetadata({
  path: "/privacy/ko",
  locale: "ko",
  title: "개인정보 처리방침 — garam",
  description: "garam이 무엇을 왜 두고 어떻게 지우는지 적습니다.",
});

export const dynamic = "force-dynamic";

/** Which text is served depends on the day of the request. */
export default function PrivacyKoPage() {
  return inEffect(PRIVACY_EFFECTIVE_DATE) ? (
    <NewPrivacyKo at="" />
  ) : (
    <OldPrivacyKo at="" />
  );
}
