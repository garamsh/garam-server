// The reads a browser may ask for over GET, by name, each with the
// arguments it takes. Each is the function a Server Action called, run
// for the same session cookie. Search is not one of them: its words
// would be left in the access logs of whatever an address passes.
import "server-only";

import { z } from "zod";

import { readNotifications } from "@/features/auth";

import { listBotWorkspacePorts } from "./bot-workspace-ports";
import { listMyChatCards } from "./chat-cards";
import {
  commentsServedOn,
  readComments,
  readSharedPage,
} from "./cowork-comment-actions";
import {
  getPage,
  getManagers,
  getSharing,
  listChildren,
  listFilePages,
  listPageBlocks,
  listPages,
  listTemplates,
  listVersions,
  queryView,
} from "./cowork-pages";
import {
  getTask,
  listMyDoneTasks,
  listMyNotices,
  listMyTasks,
  listPageTasks,
  listQuestions,
} from "./cowork-tasks-reads";
import { listMyCoworkAgenda } from "./my-cowork-agenda";
import { newestMessage } from "./newest-message";
import { offersNewFolder } from "./offers-new-folder";
import {
  mayKeepSeats,
  readOlderApplication,
  readSeatApplications,
  readSeatLetters,
  readSeatMembers,
  readSeatRights,
  readSeats,
  readSeatTeams,
  readSeatTerms,
} from "./seat-port";
import {
  readBotSkills,
  readLibraryOrgs,
  readSkillLibrary,
  readSkillText,
} from "./skill-library";
import {
  readRule,
  readRuleHistory,
  readRuleNames,
  readRules,
} from "./permission-port";
import {
  readSkill,
  readSkillMembers,
  readSkills,
  readSkillTeams,
  readSkillVersion,
} from "./skill-port";
import { readAbouts, readTeamsScreen } from "./team-port";

/** The most members' lines one read of them names. */
export const ABOUTS_AT_ONCE = 50;

// An ID goes into the backend's path, where a dot segment would fold it
// into another one.
const inPath = (id: string) => id !== "." && id !== "..";
const Id = z.string().min(1).max(512).refine(inPath);
const Token = z.string().max(4096);
const page = z.tuple([Id, Id]);
const org = z.tuple([Id]);
const none = z.tuple([]);
// A list of every organization also takes one of them to read alone.
// An argument left out before it arrives as null.
const listed = z.tuple([
  Token.nullish().transform((one) => one ?? undefined),
  Id.optional(),
]);

function read<S extends z.ZodType<unknown[]>>(
  args: S,
  run: (...given: z.output<S>) => Promise<unknown>,
) {
  return (given: unknown) => {
    const parsed = args.safeParse(given);
    return parsed.success ? run(...parsed.data) : undefined;
  };
}

const READS = {
  getPage: read(page, getPage),
  listPages: read(
    z.tuple([Id, Id.nullable(), z.boolean(), z.boolean().optional()]),
    listPages,
  ),
  listFilePages: read(z.tuple([Id, Token]), listFilePages),
  listTemplates: read(org, listTemplates),
  listChildren: read(
    z.union([z.tuple([Id, Id]), z.tuple([Id, Id, Token])]),
    listChildren,
  ),
  queryView: read(
    z.tuple([
      Id,
      Id,
      Id,
      z.object({
        timeZone: z.string().max(128),
        from: z.string().max(64).optional(),
        to: z.string().max(64).optional(),
        // Only ever empty: it takes a borrowed view's filter off.
        filter: z.array(z.never()).optional(),
        sort: z
          .array(
            z.object({
              property: z.string().max(128),
              direction: z.enum(["ascending", "descending"]),
            }),
          )
          .max(5)
          .optional(),
        pageToken: Token.optional(),
      }),
    ]),
    queryView,
  ),
  listVersions: read(page, listVersions),
  listPageBlocks: read(page, listPageBlocks),
  getSharing: read(page, getSharing),
  getManagers: read(page, getManagers),
  getTask: read(page, getTask),
  listPageTasks: read(page, listPageTasks),
  listQuestions: read(page, listQuestions),
  listMyTasks: read(listed, listMyTasks),
  listMyDoneTasks: read(listed, listMyDoneTasks),
  listMyNotices: read(listed, listMyNotices),
  listMyChatCards: read(listed, listMyChatCards),
  readComments: read(
    z.tuple([
      z.union([z.object({ org: Id }), z.object({ share: Id })]),
      // A shared page is its own page, and is named by no other.
      z.string().max(512).refine(inPath),
      z.object({
        thread: Id.optional(),
        resolved: z.boolean().optional(),
        after: Token.optional(),
      }),
    ]),
    readComments,
  ),
  commentsServedOn: read(page, commentsServedOn),
  readSharedPage: read(z.tuple([Id]), readSharedPage),
  readTeamsScreen: read(org, readTeamsScreen),
  // No more IDs than one address holds; the browser asks in parts.
  readAbouts: read(z.tuple([Id, z.array(Id).max(ABOUTS_AT_ONCE)]), readAbouts),
  readSeats: read(org, readSeats),
  readSeatTerms: read(page, readSeatTerms),
  readSeatRights: read(page, readSeatRights),
  readSeatMembers: read(org, readSeatMembers),
  readSeatTeams: read(org, readSeatTeams),
  mayKeepSeats: read(org, mayKeepSeats),
  readOlderApplication: read(
    z.tuple([Id, Id, z.number().int()]),
    readOlderApplication,
  ),
  readSeatLetters: read(none, readSeatLetters),
  readSeatApplications: read(none, readSeatApplications),
  offersNewFolder: read(org, offersNewFolder),
  listMyCoworkAgenda: read(org, listMyCoworkAgenda),
  listBotWorkspacePorts: read(z.tuple([Id, Id, Id]), listBotWorkspacePorts),
  newestMessage: read(page, newestMessage),
  readNotifications: read(none, readNotifications),
  readRules: read(org, readRules),
  readRule: read(page, readRule),
  readRuleNames: read(org, readRuleNames),
  readRuleHistory: read(
    z.tuple([Id, Id, z.string().max(1000)]),
    readRuleHistory,
  ),
  readSkills: read(org, readSkills),
  readSkill: read(page, readSkill),
  readSkillVersion: read(z.tuple([Id, Id, z.number().int()]), readSkillVersion),
  readSkillTeams: read(org, readSkillTeams),
  readSkillMembers: read(org, readSkillMembers),
  readSkillLibrary: read(none, readSkillLibrary),
  readLibraryOrgs: read(none, readLibraryOrgs),
  readBotSkills: read(page, readBotSkills),
  readSkillText: read(page, readSkillText),
};

export type CoworkReadName = keyof typeof READS;

/**
 * The named read over these arguments, or why there is none: a name not
 * listed, or arguments it does not take.
 */
export function coworkRead(
  name: string,
  given: unknown,
): { read: Promise<unknown> } | { refused: "name" | "arguments" } {
  if (!Object.hasOwn(READS, name)) return { refused: "name" };
  const found = READS[name as CoworkReadName](given);
  return found ? { read: found } : { refused: "arguments" };
}
