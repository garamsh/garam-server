import type { MessageKey } from "@/lib/messages";

/** One row of the console's menu and the sections it stands for. */
export type ConsoleRowItem = {
  label: MessageKey;
  /** Where the row leads, below the organization. */
  segment: string;
  /** Other sections whose pages mark the row. */
  also?: readonly string[];
};

/** The console's menu, in order, by group. */
export const CONSOLE_MENU: readonly {
  title: MessageKey;
  rows: readonly ConsoleRowItem[];
}[] = [
  {
    title: "console.group.access",
    rows: [
      {
        label: "console.menu.members",
        segment: "members",
        also: ["people", "projects", "registered-bots"],
      },
      { label: "console.menu.teams", segment: "teams" },
      { label: "console.menu.permissions", segment: "permissions" },
      { label: "console.menu.access", segment: "audit" },
    ],
  },
  {
    title: "console.group.bots",
    rows: [
      { label: "console.menu.work", segment: "work" },
      { label: "console.menu.clusterBots", segment: "agents" },
      { label: "console.menu.skills", segment: "skills" },
      { label: "console.menu.connectors", segment: "connectors" },
    ],
  },
  {
    title: "console.group.org",
    rows: [
      { label: "console.menu.products", segment: "products" },
      { label: "console.menu.settings", segment: "settings" },
    ],
  },
];

/** The row a section's pages mark. */
export function consoleRowOf(segment: string): ConsoleRowItem | undefined {
  return CONSOLE_MENU.flatMap((group) => group.rows).find(
    (row) => row.segment === segment || row.also?.includes(segment),
  );
}
