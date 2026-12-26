import type { Metadata } from "next";
import { notFound } from "next/navigation";

import { readSkills } from "@/features/orgs/actions";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

import { ConsoleSkillsStart } from "../../../../_components/skills/start";

/** Head metadata for the route; Next.js reads it by name. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("skills.title") };
}

/**
 * The start of the organization's skills (garam ADR-0429), which a
 * server without skills has no page for.
 */
export default async function CoworkSkillsPage({
  params,
}: {
  params: Promise<{ org: string }>;
}) {
  const { org } = await params;
  if (!(await readSkills(org)).ok) notFound();
  return <ConsoleSkillsStart org={org} />;
}
