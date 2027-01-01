import type { Metadata } from "next";
import { notFound } from "next/navigation";

import { env } from "@/env";
import { pageMetadata } from "@/lib/page-metadata";

import { HelpKo } from "../_components/ko";

export const metadata: Metadata = pageMetadata({
  path: "/help/ko",
  locale: "ko",
  title: "도움말 — garam",
  description:
    "garam에서 AI 로그인이 안 되거나 봇이 답하지 않을 때 해 볼 것과 문의하는 곳입니다.",
});

// Whether the deployment serves the page is read when a request arrives.
export const dynamic = "force-dynamic";

export default function HelpKoPage() {
  if (!env.GARAM_HELP_PAGE) notFound();
  return <HelpKo />;
}
