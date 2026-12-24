import { tasksServed } from "@/features/orgs/actions";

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
  return (
    <TeamScreen org={org} tasks={await tasksServed()}>
      {children}
    </TeamScreen>
  );
}
