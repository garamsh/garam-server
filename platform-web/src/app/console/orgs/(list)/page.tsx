import type { Metadata } from "next";
import { ChevronRight } from "lucide-react";
import Link from "next/link";
import { Separator } from "@garam/design/ui/separator";

import {
  lookupAgents,
  lookupChatBots,
  lookupOrgMembers,
} from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator, type Translate } from "@/lib/messages";

import { ApiUnreachable } from "../../_components/api-unreachable";
import { listConsoleOrgs } from "../../_components/console-orgs";
import { orgHref, type ConsoleOrg } from "../../_components/navigation";
import { OrgTile } from "../../_components/org-tile";
import {
  SettingsButton,
  SettingsGroup,
  SettingsPage,
  SettingsRow,
} from "../../_components/settings/frame";
import { JoinByInvitationForm } from "../_components/join-by-invitation-form";
import { CreateOrgForm } from "../new/_components/create-org-form";
import { JoinDialog } from "./_components/join-dialog";

/** Head metadata for the organizations route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("orgs.pageTitle") };
}

/**
 * How many bots and people an organization has. A count whose read was
 * not answered is left out, never shown as none.
 */
async function countsOf(org: string, t: Translate): Promise<string> {
  const [people, agents, chatBots] = await Promise.all([
    lookupOrgMembers(org),
    lookupAgents(org),
    lookupChatBots(org),
  ]);
  const counts: string[] = [];
  if (agents.status === "ok") {
    const bots =
      agents.data.length +
      (chatBots.status === "ok" ? chatBots.data.length : 0);
    counts.push(
      t(bots === 1 ? "home.count.bot.one" : "home.count.bot.other", {
        count: String(bots),
      }),
    );
  }
  if (people.status === "ok") {
    const persons = people.data.length;
    counts.push(
      t(persons === 1 ? "home.count.person.one" : "home.count.person.other", {
        count: String(persons),
      }),
    );
  }
  return counts.join(", ");
}

/** One organization of the list; the whole row leads to it. */
async function OrgRow({ org, t }: { org: ConsoleOrg; t: Translate }) {
  return (
    <SettingsRow
      leading={<OrgTile name={org.name} org={org.slug} size="lg" />}
      title={
        <Link
          href={orgHref(org.slug, "")}
          className="min-w-0 truncate outline-none after:absolute after:inset-0 focus-visible:underline"
        >
          {org.name}
        </Link>
      }
      detail={await countsOf(org.slug, t)}
    >
      <ChevronRight aria-hidden className="size-4 text-muted-foreground" />
    </SettingsRow>
  );
}

/**
 * Every organization the caller belongs to, at the settings screens'
 * width. A caller with one, or whose last is known, is sent there from
 * `/console` and does not pass here. One who belongs to none, as a new
 * account does, is offered the two ways into one (#2460 §9) in one
 * column: name a new one here and create it, the screen's one primary
 * action, or, under a rule, join by the invitation link someone sent.
 * Each field's label names it, so neither carries a heading of its own.
 */
export default async function OrgsPage() {
  const t = translator(await readLocale());
  const orgs = await listConsoleOrgs();

  if (orgs.status === "unreachable") {
    return (
      <SettingsPage title={t("orgs.title")}>
        <ApiUnreachable subject={t("orgs.subject")} />
      </SettingsPage>
    );
  }

  if (orgs.orgs.length === 0) {
    return (
      <SettingsPage title={t("orgs.title")}>
        <div className="flex w-full max-w-[30rem] flex-col gap-4">
          <CreateOrgForm />
          <Separator />
          <JoinByInvitationForm />
        </div>
      </SettingsPage>
    );
  }

  const rows = await Promise.all(orgs.orgs.map((org) => OrgRow({ org, t })));
  return (
    <SettingsPage
      title={t("orgs.title")}
      action={
        // Its two buttons wrap on a phone rather than run off it.
        <div className="flex flex-wrap justify-end gap-2">
          <JoinDialog />
          <SettingsButton asChild>
            <Link href="/console/orgs/new">{t("orgs.new")}</Link>
          </SettingsButton>
        </div>
      }
    >
      <SettingsGroup label={t("orgs.title")}>
        {rows.map((row, at) => (
          <div key={orgs.orgs[at].slug}>{row}</div>
        ))}
      </SettingsGroup>
    </SettingsPage>
  );
}
