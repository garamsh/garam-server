// The browser's side of the Cowork reads: each is a GET of
// `/reads/cowork/<name>`, so several are under way at once, and answers
// what the server function of that name does. Writes stay Server
// Actions, and a read is not sent ahead of one already made.
import { withReturnPath } from "@garam/platform-sdk-ts/return-path";

import { SIGN_IN_PATH } from "@/lib/sign-in-path";
import { unsentCopy } from "@/lib/unsent-action";

import type * as comments from "./cowork-comment-actions";
import { afterWrites } from "./cowork-order";
import type * as pages from "./cowork-pages";
import type { CoworkReadName } from "./cowork-read-table";
import type * as tasks from "./cowork-tasks-reads";

// The browser is sent to sign in once for each time the session ends:
// a person who stayed for what they had written is not asked again at
// every read.
let sentToSignIn = false;

// Every read but `commentsServedOn` answers a reply, which can say it.
function signedOut(name: CoworkReadName) {
  if (!sentToSignIn) {
    sentToSignIn = true;
    const { pathname, search } = window.location;
    window.location.assign(withReturnPath(SIGN_IN_PATH, pathname + search));
  }
  const message = unsentCopy("console.refusal.unauthenticated");
  if (name === "commentsServedOn") {
    throw Object.assign(new Error(message), { status: 401 });
  }
  return { ok: false, status: 401, message } as never;
}

async function ask(name: CoworkReadName, args: unknown[]): Promise<never> {
  // JSON has no `undefined`, so an argument left out is not sent.
  while (args.length && args.at(-1) === undefined) args.pop();
  const query = new URLSearchParams({ args: JSON.stringify(args) });
  // Sent in the same turn where nothing is being written.
  const held = afterWrites();
  if (held) await held;
  const response = await fetch(`/reads/cowork/${name}?${query}`, {
    cache: "no-store",
  });
  if (response.status === 401) return signedOut(name);
  if (!response.ok) {
    throw new Error(`the read ${name} was answered ${response.status}`);
  }
  sentToSignIn = false;
  return (await response.json()) as never;
}

function over<F extends (...args: never[]) => Promise<unknown>>(
  name: CoworkReadName,
): F {
  return ((...args: unknown[]) => ask(name, args)) as unknown as F;
}

export const getPage = over<typeof pages.getPage>("getPage");
export const listPages = over<typeof pages.listPages>("listPages");
export const listChildren = over<typeof pages.listChildren>("listChildren");
export const queryView = over<typeof pages.queryView>("queryView");
export const listVersions = over<typeof pages.listVersions>("listVersions");
export const listPageBlocks =
  over<typeof pages.listPageBlocks>("listPageBlocks");
export const getSharing = over<typeof pages.getSharing>("getSharing");
export const getManagers = over<typeof pages.getManagers>("getManagers");
export const getTask = over<typeof tasks.getTask>("getTask");
export const listPageTasks = over<typeof tasks.listPageTasks>("listPageTasks");
export const listQuestions = over<typeof tasks.listQuestions>("listQuestions");
export const listMyTasks = over<typeof tasks.listMyTasks>("listMyTasks");
export const listMyDoneTasks =
  over<typeof tasks.listMyDoneTasks>("listMyDoneTasks");
export const listMyNotices = over<typeof tasks.listMyNotices>("listMyNotices");
export const readComments = over<typeof comments.readComments>("readComments");
export const commentsServedOn =
  over<typeof comments.commentsServedOn>("commentsServedOn");
export const readSharedPage =
  over<typeof comments.readSharedPage>("readSharedPage");
