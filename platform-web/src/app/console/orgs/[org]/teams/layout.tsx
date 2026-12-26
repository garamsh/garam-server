import { lookupCoworkPeople, mayApplySkills } from "@/features/orgs";
import { tasksServed } from "@/features/orgs/actions";
import {
  GaramApiError,
  GaramContractError,
  GaramUnreachableError,
} from "@/lib/garam";
import { checkPermissions } from "@/lib/permission-check";

import { listConsoleOrgs } from "../../../_components/console-orgs";
import { settle } from "../../../_components/read-chats";
import { TeamScreen } from "./_components/team-screen";

type Props = {
  params: Promise<{ org: string }>;
  children: React.ReactNode;
};

// Whom a task may be written for, as Cowork lists them: nobody where
// the lists were not read.
async function assignees(org: string) {
  try {
    return await lookupCoworkPeople(org);
  } catch (error) {
    if (
      error instanceof GaramApiError ||
      error instanceof GaramContractError ||
      error instanceof GaramUnreachableError
    ) {
      return [];
    }
    throw error;
  }
}

// Whom a task may be written for, or none where no task may be made:
// the server keeps none, or the account may not write (as Cowork asks).
async function taskPeople(org: string) {
  const [served, permissions, people] = await Promise.all([
    tasksServed(),
    checkPermissions(org, { write: { action: "iam:document.write" } }),
    assignees(org),
  ]);
  if (!served || permissions.get("write") === "denied") return undefined;
  return people;
}

/**
 * The Teams screen stands in the layout, so it keeps what it has read
 * while the address moves between the teams and one team: the console
 * reads the route behind each move (ADR-0358), which would otherwise
 * draw the screen again from nothing.
 */
export default async function TeamsLayout({ params, children }: Props) {
  const { org } = await params;
  const [people, list, opensSkills] = await Promise.all([
    taskPeople(org),
    settle(listConsoleOrgs()),
    mayApplySkills(org),
  ]);
  const orgName =
    list?.status === "ok"
      ? list.orgs.find((one) => one.slug === org)?.name
      : undefined;
  return (
    <TeamScreen
      org={org}
      assignees={people}
      orgName={orgName}
      opensSkills={opensSkills}
    >
      {children}
    </TeamScreen>
  );
}
