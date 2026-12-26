import type { Metadata } from "next";

import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

import { SkillsScreen } from "./skills-screen";

/** Head metadata for the skills route; Next.js reads it by name. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("skills.title") };
}

/** The organization's skills (garam ADR-0429). */
export default async function SkillsPage({
  params,
}: {
  params: Promise<{ org: string }>;
}) {
  const { org } = await params;
  return <SkillsScreen org={org} />;
}
