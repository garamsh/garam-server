import { mayApplySkills } from "@/features/orgs";

import { listConsoleOrgs } from "../../../_components/console-orgs";
import { settle } from "../../../_components/read-chats";
import { TeamScreen } from "./_components/team-screen";

type Props = {
  params: Promise<{ org: string }>;
  children: React.ReactNode;
};

/**
 * The Teams screen stands in the layout, so it keeps what it has read
 * while the address moves between the teams and one team: the console
 * reads the route behind each move (ADR-0358), which would otherwise
 * draw the screen again from nothing.
 */
export default async function TeamsLayout({ params, children }: Props) {
  const { org } = await params;
  const [list, opensSkills] = await Promise.all([
    settle(listConsoleOrgs()),
    mayApplySkills(org),
  ]);
  const orgName =
    list?.status === "ok"
      ? list.orgs.find((one) => one.slug === org)?.name
      : undefined;
  return (
    <TeamScreen org={org} orgName={orgName} opensSkills={opensSkills}>
      {children}
    </TeamScreen>
  );
}
