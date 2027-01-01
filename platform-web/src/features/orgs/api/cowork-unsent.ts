import type { ReplyStore } from "@garam/design/cowork/port/port.ts";
import { forgetUnsent } from "@garam/design/cowork/window/unsent.ts";

import { forgetSends, noteBox } from "./cowork-sends";

const PREFIX = "garam-cowork-unsent:";
// The drafts and cards of tasks an earlier release kept.
const TASKS_KEPT = "garam.unsent.";

/**
 * What is written and not sent, kept in this browser, told to nobody.
 * The screens' key names the writer and their organization.
 */
export const replyStore: ReplyStore = {
  async readReply(key) {
    return localStorage.getItem(PREFIX + key) ?? "";
  },
  async keepReply(key, text) {
    noteBox(key, text);
    localStorage.setItem(PREFIX + key, text);
  },
  async dropReply(key) {
    noteBox(key, "");
    localStorage.removeItem(PREFIX + key);
  },
};

/** Whether words not sent are kept under the screens' key. */
export function holdsUnsent(key: string): boolean {
  try {
    return !!localStorage.getItem(PREFIX + key);
  } catch {
    return false;
  }
}

/** Drops all that was not sent, as the person signs out. */
export function dropUnsent() {
  forgetUnsent();
  forgetSends();
  try {
    const kept = Array.from({ length: localStorage.length }, (_, i) =>
      localStorage.key(i),
    );
    for (const key of kept) {
      if (key?.startsWith(PREFIX) || key?.startsWith(TASKS_KEPT)) {
        localStorage.removeItem(key);
      }
    }
  } catch {
    // A browser that keeps nothing for this site has nothing to drop.
  }
}
