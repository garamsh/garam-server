// The Cowork reads a browser may ask for over GET, by name, each with
// the arguments it takes. Each is the function a Server Action called,
// run for the same session cookie. Search is not one of them: its words
// would be left in the access logs of whatever an address passes.
import "server-only";

import { z } from "zod";

import {
  commentsServedOn,
  readComments,
  readSharedPage,
} from "./cowork-comment-actions";
import {
  getPage,
  getSharing,
  listPageBlocks,
  listPages,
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

// An ID goes into the backend's path, where a dot segment would fold it
// into another one.
const inPath = (id: string) => id !== "." && id !== "..";
const Id = z.string().min(1).max(512).refine(inPath);
const Token = z.string().max(4096);
const page = z.tuple([Id, Id]);
const token = z.tuple([Token.optional()]);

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
  queryView: read(
    z.tuple([
      Id,
      Id,
      Id,
      z.object({
        timeZone: z.string().max(128),
        from: z.string().max(64).optional(),
        to: z.string().max(64).optional(),
      }),
    ]),
    queryView,
  ),
  listVersions: read(page, listVersions),
  listPageBlocks: read(page, listPageBlocks),
  getSharing: read(page, getSharing),
  getTask: read(page, getTask),
  listPageTasks: read(page, listPageTasks),
  listQuestions: read(page, listQuestions),
  listMyTasks: read(token, listMyTasks),
  listMyDoneTasks: read(token, listMyDoneTasks),
  listMyNotices: read(token, listMyNotices),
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
