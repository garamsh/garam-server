// What the browser keeps of tasks not yet sent, and of the tasks a chat
// made: under the signed-in person's ID, read by nobody else, told to
// no server and dropped at sign-out. Every write may throw, where the
// browser keeps nothing for this site.
import type { TaskDraft } from "@garam/design/cowork/port/model.ts";

const PREFIX = "garam.unsent.";
const REPLY = `${PREFIX}reply.`;
const DRAFT = `${PREFIX}draft.`;
const CARDS = `${PREFIX}cards.`;

const keys = (prefix: string) => {
  const found: string[] = [];
  for (let i = 0; i < localStorage.length; i++) {
    const key = localStorage.key(i);
    if (key?.startsWith(prefix)) found.push(key);
  }
  return found;
};

function readJson(key: string): unknown {
  const kept = localStorage.getItem(key);
  if (kept === null) return undefined;
  try {
    return JSON.parse(kept);
  } catch {
    return undefined;
  }
}

export const readKeptReply = (key: string) =>
  localStorage.getItem(REPLY + key) ?? "";
export const keepReplyText = (key: string, text: string) =>
  localStorage.setItem(REPLY + key, text);
export const dropKeptReply = (key: string) =>
  localStorage.removeItem(REPLY + key);

const isDraft = (kept: unknown): kept is TaskDraft =>
  typeof kept === "object" &&
  kept !== null &&
  "id" in kept &&
  "writer" in kept &&
  "page" in kept &&
  "after" in kept &&
  "buttons" in kept &&
  Array.isArray(kept.buttons);

/**
 * The drafts on a page of an organization, whoever wrote them: the
 * screens show a person their own, which `writer` tells.
 */
export const readDrafts = (org: string, page: string): TaskDraft[] =>
  keys(DRAFT)
    .map(readJson)
    .filter(isDraft)
    .filter((draft) => draft.page === page && draft.writer.endsWith(` ${org}`));

export const keepDraft = (draft: TaskDraft) =>
  localStorage.setItem(DRAFT + draft.id, JSON.stringify(draft));
export const dropDraft = (id: string) => localStorage.removeItem(DRAFT + id);

const cardsKey = (person: string, org: string) => `${CARDS}${person} ${org}`;

/** The task pages made from each message of an organization's chats. */
export function readCards(
  person: string,
  org: string,
): Record<string, string[]> {
  const kept = readJson(cardsKey(person, org));
  if (typeof kept !== "object" || kept === null) return {};
  return Object.fromEntries(
    Object.entries(kept).filter(
      (entry): entry is [string, string[]] =>
        Array.isArray(entry[1]) &&
        entry[1].every((page) => typeof page === "string"),
    ),
  );
}

export function keepCard(
  person: string,
  org: string,
  message: string,
  page: string,
) {
  const cards = readCards(person, org);
  const pages = cards[message] ?? [];
  if (pages.includes(page)) return;
  localStorage.setItem(
    cardsKey(person, org),
    JSON.stringify({ ...cards, [message]: [...pages, page] }),
  );
}

/** Drops everything kept here, as the person signs out. */
export function forgetKept() {
  for (const key of keys(PREFIX)) localStorage.removeItem(key);
}
