// The browser's side of the reads: each is a GET of
// `/reads/cowork/<name>`, so several are under way at once, and answers
// what the server function of that name does. Writes stay Server
// Actions, and a read is not sent ahead of one already made.
import { withReturnPath } from "@garam/platform-sdk-ts/return-path";

import { SIGN_IN_PATH } from "@/lib/sign-in-path";
import { unsentCopy } from "@/lib/unsent-action";

import type * as auth from "@/features/auth/actions";

import type * as ports from "./bot-workspace-ports";
import type * as cards from "./chat-cards";
import type * as comments from "./cowork-comment-actions";
import { afterWrites, shared } from "./cowork-order";
import type * as pages from "./cowork-pages";
import type { CoworkReadName } from "./cowork-read-table";
import type * as tasks from "./cowork-tasks-reads";
import type * as agenda from "./my-cowork-agenda";
import type * as newest from "./newest-message";
import type * as rules from "./permission-port";
import type * as folder from "./offers-new-folder";
import type * as seats from "./seat-port";
import type * as library from "./skill-library";
import type * as skills from "./skill-port";
import type * as teams from "./team-port";

// The browser is sent to sign in once for each time the session ends:
// a person who stayed for what they had written is not asked again at
// every read.
let sentToSignIn = false;

// These answer a reply with a `message`, which can say it. Every other
// read is rejected, as a read that failed is.
const SAYS_IT: ReadonlySet<CoworkReadName> = new Set<CoworkReadName>([
  "getPage",
  "listPages",
  "listChildren",
  "listFilePages",
  "listTemplates",
  "queryView",
  "listVersions",
  "listPageBlocks",
  "getSharing",
  "getManagers",
  "getTask",
  "listPageTasks",
  "listQuestions",
  "listMyTasks",
  "listMyDoneTasks",
  "listMyNotices",
  "listMyChatCards",
  "readComments",
  "readSharedPage",
  "readRules",
  "readRule",
  "readRuleNames",
  "readRuleHistory",
  "readSkills",
  "readSkill",
  "readSkillVersion",
  "readSkillTeams",
  "readSkillMembers",
  "readSkillLibrary",
  "readLibraryOrgs",
  "readBotSkills",
  "readSkillText",
]);

function signedOut(name: CoworkReadName) {
  if (!sentToSignIn) {
    sentToSignIn = true;
    const { pathname, search } = window.location;
    window.location.assign(withReturnPath(SIGN_IN_PATH, pathname + search));
  }
  const message = unsentCopy("console.refusal.unauthenticated");
  if (!SAYS_IT.has(name)) {
    throw Object.assign(new Error(message), { status: 401 });
  }
  return { ok: false, status: 401, message } as never;
}

async function ask(name: CoworkReadName, args: unknown[]): Promise<never> {
  // JSON has no `undefined`, so an argument left out is not sent.
  while (args.length && args.at(-1) === undefined) args.pop();
  const query = new URLSearchParams({ args: JSON.stringify(args) });
  const address = `/reads/cowork/${name}?${query}`;
  const answered = await shared(address, async () => {
    // Sent in the same turn where nothing is being written.
    const held = afterWrites();
    if (held) await held;
    const response = await fetch(address, { cache: "no-store" });
    if (response.status === 401) return { ended: true };
    if (!response.ok) {
      throw new Error(`the read ${name} was answered ${response.status}`);
    }
    return { body: (await response.json()) as unknown };
  });
  if (answered.ended) return signedOut(name);
  sentToSignIn = false;
  return answered.body as never;
}

function over<F extends (...args: never[]) => Promise<unknown>>(
  name: CoworkReadName,
): F {
  return ((...args: unknown[]) => ask(name, args)) as unknown as F;
}

export const getPage = over<typeof pages.getPage>("getPage");
export const listPages = over<typeof pages.listPages>("listPages");
export const listFilePages = over<typeof pages.listFilePages>("listFilePages");
export const listTemplates = over<typeof pages.listTemplates>("listTemplates");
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
export const listMyChatCards =
  over<typeof cards.listMyChatCards>("listMyChatCards");
export const readComments = over<typeof comments.readComments>("readComments");
export const commentsServedOn =
  over<typeof comments.commentsServedOn>("commentsServedOn");
export const readSharedPage =
  over<typeof comments.readSharedPage>("readSharedPage");
export const readTeamsScreen =
  over<typeof teams.readTeamsScreen>("readTeamsScreen");
export const readSeats = over<typeof seats.readSeats>("readSeats");
export const readSeatTerms = over<typeof seats.readSeatTerms>("readSeatTerms");
export const readSeatRights =
  over<typeof seats.readSeatRights>("readSeatRights");
export const readSeatMembers =
  over<typeof seats.readSeatMembers>("readSeatMembers");
export const readSeatTeams = over<typeof seats.readSeatTeams>("readSeatTeams");
export const mayKeepSeats = over<typeof seats.mayKeepSeats>("mayKeepSeats");
export const readOlderApplication = over<typeof seats.readOlderApplication>(
  "readOlderApplication",
);
export const readSeatLetters =
  over<typeof seats.readSeatLetters>("readSeatLetters");
export const readSeatApplications = over<typeof seats.readSeatApplications>(
  "readSeatApplications",
);
export const offersNewFolder =
  over<typeof folder.offersNewFolder>("offersNewFolder");
export const listMyCoworkAgenda =
  over<typeof agenda.listMyCoworkAgenda>("listMyCoworkAgenda");
export const listBotWorkspacePorts = over<typeof ports.listBotWorkspacePorts>(
  "listBotWorkspacePorts",
);
export const newestMessage = over<typeof newest.newestMessage>("newestMessage");
export const readNotifications =
  over<typeof auth.readNotifications>("readNotifications");

export const readRules = over<typeof rules.readRules>("readRules");
export const readRule = over<typeof rules.readRule>("readRule");
export const readRuleHistory =
  over<typeof rules.readRuleHistory>("readRuleHistory");
export const readRuleNames = over<typeof rules.readRuleNames>("readRuleNames");
export const readSkills = over<typeof skills.readSkills>("readSkills");
export const readSkill = over<typeof skills.readSkill>("readSkill");
export const readSkillVersion =
  over<typeof skills.readSkillVersion>("readSkillVersion");
export const readSkillTeams =
  over<typeof skills.readSkillTeams>("readSkillTeams");
export const readSkillMembers =
  over<typeof skills.readSkillMembers>("readSkillMembers");
export const readSkillLibrary =
  over<typeof library.readSkillLibrary>("readSkillLibrary");
export const readLibraryOrgs =
  over<typeof library.readLibraryOrgs>("readLibraryOrgs");
export const readBotSkills =
  over<typeof library.readBotSkills>("readBotSkills");
export const readSkillText =
  over<typeof library.readSkillText>("readSkillText");

// The server's limit of one read, asked for in parts and put together.
const ABOUTS_AT_ONCE = 50;
const aboutsOf = over<typeof teams.readAbouts>("readAbouts");

export const readAbouts: typeof teams.readAbouts = async (org, ids) => {
  const parts: string[][] = [];
  for (let at = 0; at < ids.length; at += ABOUTS_AT_ONCE) {
    parts.push(ids.slice(at, at + ABOUTS_AT_ONCE));
  }
  const answers = await Promise.all(parts.map((part) => aboutsOf(org, part)));
  const data: Record<string, string> = {};
  for (const answer of answers) {
    if (!answer.ok) return answer;
    Object.assign(data, answer.data);
  }
  return { ok: true, data };
};
