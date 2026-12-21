import { suspendOrgMember } from "@/features/orgs/actions";

import type { UndoResult } from "./undo-toast";

/**
 * Suspends or resumes a member as an undoable write: the result is the
 * shape the undo toast takes, with garam's refusal as its message.
 */
export async function sendSuspension(
  org: string,
  member: string,
  act: "suspend" | "resume",
): Promise<UndoResult> {
  const data = new FormData();
  data.set("org", org);
  data.set("member", member);
  data.set("act", act);
  const state = await suspendOrgMember({ status: "idle" }, data);
  return state.status === "suspended" || state.status === "resumed"
    ? { ok: true }
    : { ok: false, message: state.status === "error" ? state.message : "" };
}
