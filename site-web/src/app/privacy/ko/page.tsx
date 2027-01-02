import type { Metadata } from "next";

import { pageMetadata } from "@/lib/page-metadata";

import { editionInUse } from "../_components/editions";
import { PrivacyEdition } from "../_components/edition-page";

export const metadata: Metadata = pageMetadata({
  path: "/privacy/ko",
  locale: "ko",
  title: "개인정보 처리방침 — garam",
  description: "garam이 무엇을 왜 두고 어떻게 지우는지 적습니다.",
});

export const dynamic = "force-dynamic";

/** The text in use on the day of the request. */
export default function PrivacyKoPage() {
  return <PrivacyEdition day={editionInUse()} lang="ko" at="" />;
}
