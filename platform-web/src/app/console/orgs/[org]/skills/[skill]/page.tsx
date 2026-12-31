import { SkillsScreen } from "../skills-screen";
import { CONSOLE_METADATA } from "@/lib/console-metadata";

/** Head metadata for one skill's route; Next.js reads it by name. */
export const metadata = CONSOLE_METADATA;

/** One skill of the organization, by the ID of its page. */
export default async function SkillPage({
  params,
}: {
  params: Promise<{ org: string; skill: string }>;
}) {
  const { org, skill } = await params;
  return <SkillsScreen org={org} open={decodeURIComponent(skill)} />;
}
