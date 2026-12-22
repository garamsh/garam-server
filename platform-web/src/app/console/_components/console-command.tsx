import { CommandPalette } from "./command-palette";
import { listConsoleOrgs } from "./console-orgs";
import { settle } from "./read-chats";

/**
 * Hands the command palette the organizations it offers. An API that
 * failed or did not answer leaves it offering sections and the theme alone.
 */
export async function ConsoleCommand() {
  const orgs = await settle(listConsoleOrgs());
  return <CommandPalette orgs={orgs?.status === "ok" ? orgs.orgs : null} />;
}
