import type { Metadata } from "next";

import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

import { SkillsScreen } from "../skills-screen";

/** Head metadata for one skill's route; Next.js reads it by name. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("skills.pageTitle") };
}

/** One skill of the organization, by the ID of its page. */
export default async function SkillPage({
  params,
}: {
  params: Promise<{ org: string; skill: string }>;
}) {
  const { org, skill } = await params;
  return <SkillsScreen org={org} open={decodeURIComponent(skill)} />;
}
