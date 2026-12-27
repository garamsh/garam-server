import { startTransition } from "react";

import { logOut } from "@/features/auth/actions";
import { dropDrafts, dropUnsent } from "@/features/orgs/actions";

import { dropPorts } from "./cowork/ports";
import { sendWaitingActs } from "./undo-toast";

/**
 * Signs out. What the person had not kept leaves with them, and the
 * session ends once the writing kept in the browser is deleted
 * (ADR-0440).
 */
export function signOut() {
  sendWaitingActs();
  dropPorts();
  dropUnsent();
  startTransition(async () => {
    await dropDrafts();
    await logOut();
  });
}
