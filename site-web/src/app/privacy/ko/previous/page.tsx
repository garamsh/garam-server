import type { Metadata } from "next";
import { redirect } from "next/navigation";

import { pageMetadata } from "@/lib/page-metadata";

import { PrivacyEdition } from "../../_components/edition-page";
import { previousEdition } from "../../_components/editions";

export const metadata: Metadata = pageMetadata({
  path: "/privacy/ko/previous",
  locale: "ko",
  title: "개인정보 처리방침 (이전 판) — garam",
  description: "garam이 무엇을 왜 두고 어떻게 지우는지 적습니다.",
});

export const dynamic = "force-dynamic";

/** The text that was in use before the one in use. */
export default function PrivacyKoPreviousPage() {
  const day = previousEdition();
  if (!day) redirect("/privacy/ko");
  return <PrivacyEdition day={day} lang="ko" at="/previous" />;
}
