import {
  slugFromGrn,
  type WorkAnswer,
  type WorkTask,
  type WorkTaskPage,
} from "@/features/orgs";

import { orgHref } from "../../../../_components/navigation";

/** One task of a bot's, as the tables draw it. */
export type WorkRow = {
  /** Who the bot is: its GRN, what it is called, its page and its look. */
  bot: {
    grn: string;
    name: string;
    href: string;
    look?: WorkTask["bot"]["look"];
  };
  at: string;
  /** Absent where the server told the reader of none. */
  task?: { title: string; unreadable: boolean; said?: string };
};

/** A page of rows as it was read, or why it was not. */
export type WorkRead =
  | { status: "ok"; rows: WorkRow[]; next?: string }
  | { status: "forbidden" }
  | { status: "unreachable" }
  | { status: "missing" };

/** A bot as a table names it. */
export function workBot(org: string, bot: WorkTask["bot"]): WorkRow["bot"] {
  const identifier = slugFromGrn(bot.id);
  return {
    grn: bot.id,
    name: bot.name || identifier,
    href: orgHref(org, `agents/${identifier}`),
    look: bot.look,
  };
}

export function workRead(
  org: string,
  read: WorkAnswer<WorkTaskPage>,
): WorkRead {
  if (read.status !== "ok") return read;
  return {
    status: "ok",
    next: read.data.nextPageToken,
    rows: read.data.tasks.map(({ bot, at, said, task }) => ({
      bot: workBot(org, bot),
      at,
      task: task && {
        title: task.title,
        unreadable: task.unreadable === true,
        said,
      },
    })),
  };
}
