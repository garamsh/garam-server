import type { Metadata } from "next";

import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

import { SkillsScreen } from "./skills-screen";
import { answered } from "../../../_components/answered";
import { Remembered } from "../../../_components/remembered";
import { stamp } from "../../../_components/stamp";

/** Head metadata for the skills route; Next.js reads it by name. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("skills.pageTitle") };
}

/** How long the browser may draw the screen again from memory. */
export const unstable_dynamicStaleTime = 1800;

/** The organization's skills (garam ADR-0429). */
export default async function SkillsPage({
  params,
}: {
  params: Promise<{ org: string }>;
}) {
  const { org } = await params;
  async function again() {
    "use server";
    return answered(view(org));
  }
  return (
    <Remembered stamp={stamp()} again={again}>
      {await answered(view(org))}
    </Remembered>
  );
}

async function view(org: string) {
  return <SkillsScreen org={org} />;
}
