import type { Metadata } from "next";
import { notFound } from "next/navigation";

import { env } from "@/env";
import { pageMetadata } from "@/lib/page-metadata";

import { HelpEn } from "./_components/en";

export const metadata: Metadata = pageMetadata({
  path: "/help",
  locale: "en",
  title: "Help — garam",
  description:
    "What to try in garam when you can’t sign in to an AI or a bot doesn’t answer, and how to contact us.",
});

// Whether the deployment serves the page is read when a request arrives.
export const dynamic = "force-dynamic";

export default function HelpPage() {
  if (!env.GARAM_HELP_PAGE) notFound();
  return <HelpEn />;
}
