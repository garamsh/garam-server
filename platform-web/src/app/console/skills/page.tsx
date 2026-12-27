import type { Metadata } from "next";

import { mayApplySkills } from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { siteUrl } from "@/lib/site-url";

import { chooseOrg } from "../_components/chosen-org";
import { listConsoleOrgs } from "../_components/console-orgs";
import { settle } from "../_components/read-chats";
import { ConsoleSkillLibrary } from "../_components/skills/library";

/** Head metadata for the skill library, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("skills.title") };
}

/** The skills there are to add (ADR-0399, garam ADR-0431). */
export default async function MySkillsPage() {
  const list = await settle(listConsoleOrgs());
  const org = list?.status === "ok" ? await chooseOrg(list.orgs) : null;
  const writes = org && (await mayApplySkills(org)) ? org : undefined;
  return (
    <div data-fill className="flex min-h-0 flex-1 flex-col">
      <ConsoleSkillLibrary org={writes} download={siteUrl("/download")} />
    </div>
  );
}
