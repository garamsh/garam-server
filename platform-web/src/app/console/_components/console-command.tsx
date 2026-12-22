import { chooseOrg } from "./chosen-org";
import { CommandPalette } from "./command-palette";
import { listConsoleOrgs } from "./console-orgs";
import { settle } from "./read-chats";

/**
 * Hands the command palette the organizations it offers. An API that
 * failed or did not answer leaves it offering sections and the theme alone.
 */
export async function ConsoleCommand() {
  const orgs = await settle(listConsoleOrgs());
  const list = orgs?.status === "ok" ? orgs.orgs : null;
  return (
    <CommandPalette orgs={list} chosen={list && (await chooseOrg(list))} />
  );
}
