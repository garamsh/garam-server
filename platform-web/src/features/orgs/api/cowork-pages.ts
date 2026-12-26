"use server";

import { revalidatePath } from "next/cache";
import { z } from "zod";

import {
  GaramApiError,
  garamFetchAuthenticated,
  parserFor,
  refusal,
} from "@/lib/garam";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import type { components } from "@garam/platform-sdk-ts/api";

import { PageListParser, PageParser, PageShape } from "./cowork-page-shapes";
import { wordedRefusal } from "./cowork-refusal";
import { SharingParser } from "./cowork-sharing";

type Schemas = components["schemas"];

/**
 * What a page operation answers. A thrown error's words do not reach
 * the browser, so an expected refusal is returned with its sentence.
 */
export type Reply<T> =
  { ok: true; value: T } | { ok: false; status: number; message: string };

const ViewAnswerParser = parserFor<Schemas["CoworkViewAnswer"]>()(
  z.object({
    pages: z.array(PageShape),
    groups: z
      .array(z.object({ key: z.string().optional(), count: z.number() }))
      .optional(),
    nextPageToken: z.string().optional(),
  }),
);
const VersionShape = z.object({
  version: z.number(),
  name: z.string().optional(),
  kind: z.enum([
    "create",
    "edit",
    "properties",
    "sheet",
    "move",
    "trash",
    "restore",
    "file",
    "run",
    "revert",
    "takeBack",
  ]),
  parent: z.string().optional(),
  title: z.string(),
  body: z.string().optional(),
  properties: z.record(z.string(), z.unknown()),
  sheet: PageShape.shape.sheet.optional(),
  editor: z.string(),
  authors: z.array(z.string()),
  causes: z.array(z.custom<Schemas["CoworkPageCause"]>()).optional(),
  errands: z.array(z.custom<Schemas["CoworkErrandAuthor"]>()).optional(),
  at: z.string(),
});
const VersionParser = parserFor<Schemas["CoworkPageVersion"]>()(VersionShape);
const VersionListParser = parserFor<Schemas["CoworkPageVersionList"]>()(
  z.object({ versions: z.array(VersionShape) }),
);
const BlocksParser = parserFor<Schemas["CoworkPageBlocks"]>()(
  z.object({
    version: z.number(),
    blocks: z.array(z.custom<Schemas["CoworkBlock"]>()),
  }),
);
const EditParser = parserFor<Schemas["CoworkPageEditAnswer"]>()(
  z.object({
    outcome: z.enum(["applied", "retry"]),
    version: z.number().optional(),
    reason: z.enum(["writing", "changed"]).optional(),
    retryAt: z.string().optional(),
    blocks: z.array(z.string()).optional(),
  }),
);
const RevertParser = parserFor<Schemas["CoworkPageRevertAnswer"]>()(
  z.object({
    pages: z.array(
      z.object({
        page: z.string(),
        outcome: z.enum(["changed", "trashed", "restored"]),
        version: z.number().optional(),
      }),
    ),
  }),
);
const TakeBackParser = parserFor<Schemas["CoworkPageTakeBackAnswer"]>()(
  z.object({
    version: z.number().optional(),
    kept: z.array(z.string()),
  }),
);

// How long one call waits. The browser sends Server Actions one at a
// time, so a write that never answered would hold every save behind it.
const CALL_LIMIT_MS = 15_000;

function called<T>(
  path: string,
  parser: Parameters<typeof garamFetchAuthenticated<T>>[1],
  init?: RequestInit,
): Promise<T> {
  return garamFetchAuthenticated(path, parser, {
    ...init,
    signal: AbortSignal.timeout(CALL_LIMIT_MS),
  });
}

const MenuShape = z.object({
  order: z.array(z.string()).optional(),
  collapsed: z.array(z.string()).optional(),
  hidden: z.array(z.string()).optional(),
  favorites: z.array(z.string()).optional(),
});
const MenusParser = parserFor<Pick<Schemas["Preferences"], "cowork">>()(
  z.object({ cowork: z.record(z.string(), MenuShape).optional() }),
);
const PreviewParser = parserFor<Schemas["CoworkPageMovePreview"]>()(
  z.object({ changesAccess: z.boolean(), stamp: z.string() }),
);

const Id = z.string().min(1).max(512);
const Version = z.number().int().positive();

const cowork = (org: string) =>
  `/orgs/${encodeURIComponent(Id.parse(org))}/cowork`;
const pagePath = (org: string, id: string) =>
  `${cowork(org)}/pages/${encodeURIComponent(Id.parse(id))}`;

function send(method: string, body?: unknown): RequestInit {
  return body === undefined
    ? { method }
    : {
        method,
        headers: { "content-type": "application/json" },
        body: JSON.stringify(body),
      };
}

/** The refusals the console words itself, told apart by code alone. */
async function reply<T>(
  run: () => Promise<T>,
  noManager: "cowork.noManager" | "cowork.noManagerMove" = "cowork.noManager",
): Promise<Reply<T>> {
  try {
    return { ok: true, value: await run() };
  } catch (error) {
    const { message } = refusal(error);
    const api = error instanceof GaramApiError ? error : null;
    const code = api?.reason?.code;
    // A list that would leave a page with nobody to manage it says which
    // of the two writes would.
    const key = code === "cowork.no_manager" ? noManager : wordedRefusal(error);
    return {
      ok: false,
      status: api?.status ?? 0,
      message: key ? translator(await readLocale())(key) : message,
    };
  }
}

/** The tree and the screens drawn from it are read again. */
function redraw(org: string) {
  revalidatePath(`/console/orgs/${org}/cowork`, "layout");
}

/** Every page of a list, following its tokens. */
async function everyPage(path: string) {
  const all: Schemas["CoworkPage"][] = [];
  let token: string | undefined;
  do {
    const found = await called(
      token === undefined
        ? path
        : `${path}${path.includes("?") ? "&" : "?"}pageToken=${encodeURIComponent(token)}`,
      PageListParser,
    );
    all.push(...found.pages);
    token = found.nextPageToken;
  } while (token !== undefined);
  return all;
}

export async function listPages(
  org: string,
  parent: string | null,
  trashed: boolean,
  withoutTasks = false,
) {
  return reply(() => {
    const query = new URLSearchParams();
    if (parent !== null) query.set("parent", Id.parse(parent));
    if (trashed) query.set("trashed", "true");
    if (withoutTasks) query.set("withoutTasks", "true");
    const said = query.toString();
    return everyPage(`${cowork(org)}/pages${said ? `?${said}` : ""}`);
  });
}

/** The organization's templates the person may read (ADR-0436). */
export async function listTemplates(org: string) {
  return reply(() => everyPage(`${cowork(org)}/templates`));
}

/** One answer of the list of files, read on from `pageToken`. */
export async function listFilePages(org: string, pageToken: string) {
  return reply(() => {
    const query = new URLSearchParams({ files: "true", pageToken });
    return called(`${cowork(org)}/pages?${query}`, PageListParser);
  });
}

/**
 * One answer of the list of a page's children, in their own order, with
 * the token of the pages that follow.
 */
export async function listChildren(
  org: string,
  parent: string,
  pageToken?: string,
) {
  return reply(() => {
    const query = new URLSearchParams({ parent: Id.parse(parent) });
    if (pageToken !== undefined) query.set("pageToken", pageToken);
    return called(`${cowork(org)}/pages?${query}`, PageListParser);
  });
}

export async function getPage(org: string, id: string) {
  return reply(() => called(pagePath(org, id), PageParser));
}

export async function createPage(
  org: string,
  draft: Schemas["CoworkPageDraft"],
) {
  const made = await reply(() =>
    called(`${cowork(org)}/pages`, PageParser, send("POST", draft)),
  );
  if (made.ok) redraw(org);
  return made;
}

export async function changePage(
  org: string,
  id: string,
  change: Schemas["CoworkPageChange"],
) {
  const made = await reply(() =>
    called(pagePath(org, id), PageParser, send("PATCH", change)),
  );
  if (made.ok && change.title !== undefined) redraw(org);
  return made;
}

export async function setPageProperties(
  org: string,
  id: string,
  patch: Schemas["CoworkPropertyPatch"],
) {
  const made = await reply(() =>
    called(`${pagePath(org, id)}/properties`, PageParser, send("PATCH", patch)),
  );
  if (made.ok) redraw(org);
  return made;
}

export async function changeSheet(
  org: string,
  id: string,
  change: Schemas["CoworkSheetChange"],
) {
  const made = await reply(() =>
    called(`${pagePath(org, id)}/sheet`, PageParser, send("PUT", change)),
  );
  if (made.ok) redraw(org);
  return made;
}

export async function movePage(
  org: string,
  id: string,
  move: Schemas["CoworkPageMove"],
) {
  const made = await reply(
    () => called(`${pagePath(org, id)}/move`, PageParser, send("POST", move)),
    "cowork.noManagerMove",
  );
  if (made.ok) redraw(org);
  return made;
}

/** Asks what a move would change, and makes none (ADR-0439). */
export async function previewMove(
  org: string,
  id: string,
  move: Schemas["CoworkPageMove"],
) {
  return reply(
    () =>
      called(
        `${pagePath(org, id)}/move/preview`,
        PreviewParser,
        send("POST", move),
      ),
    "cowork.noManagerMove",
  );
}

/** How the person's Cowork menu of `org` stands (ADR-0439). */
export async function readMenu(org: string) {
  return reply(async () => {
    const { cowork: menus } = await called("/me/preferences", MenusParser);
    return menus?.[Id.parse(org)] ?? {};
  });
}

/** Replaces the lists `change` names, and no other. */
export async function changeMenu(org: string, change: Schemas["CoworkMenu"]) {
  return reply(async () => {
    await called(
      "/me/preferences",
      MenusParser,
      send("PATCH", {
        cowork: { [Id.parse(org)]: MenuShape.parse(change) },
      }),
    );
  });
}

export async function trashPage(org: string, id: string) {
  const made = await reply(() =>
    called(pagePath(org, id), PageParser, send("DELETE")),
  );
  if (made.ok) redraw(org);
  return made;
}

export async function restorePage(org: string, id: string) {
  const made = await reply(() =>
    called(`${pagePath(org, id)}/restore`, PageParser, send("POST")),
  );
  if (made.ok) redraw(org);
  return made;
}

export async function queryView(
  org: string,
  id: string,
  view: string,
  query: Schemas["CoworkViewQuery"],
) {
  return reply(() =>
    called(
      `${pagePath(org, id)}/views/${encodeURIComponent(Id.parse(view))}/query`,
      ViewAnswerParser,
      send("POST", query),
    ),
  );
}

/** The versions kept of a page, each with its body. */
export async function listVersions(org: string, id: string) {
  return reply(async () => {
    const path = `${pagePath(org, id)}/versions`;
    const { versions } = await called(path, VersionListParser);
    const whole: Schemas["CoworkPageVersion"][] = [];
    for (let at = 0; at < versions.length; at += 8) {
      whole.push(
        ...(await Promise.all(
          versions
            .slice(at, at + 8)
            .map((v) => called(`${path}/${v.version}`, VersionParser)),
        )),
      );
    }
    return whole;
  });
}

export async function nameVersion(
  org: string,
  id: string,
  version: number,
  name: string,
) {
  return reply(() =>
    called(
      `${pagePath(org, id)}/versions/${Version.parse(version)}/name`,
      VersionParser,
      send("PUT", { name }),
    ),
  );
}

export async function revertPage(
  org: string,
  id: string,
  revert: Schemas["CoworkPageRevert"],
) {
  const made = await reply(() =>
    called(`${pagePath(org, id)}/revert`, RevertParser, send("POST", revert)),
  );
  if (made.ok) redraw(org);
  return made;
}

export async function takeBackPageChanges(
  org: string,
  id: string,
  takeBack: Schemas["CoworkPageTakeBack"],
) {
  const made = await reply(() =>
    called(
      `${pagePath(org, id)}/take-back`,
      TakeBackParser,
      send("POST", takeBack),
    ),
  );
  if (made.ok) redraw(org);
  return made;
}

export async function listPageBlocks(org: string, id: string) {
  return reply(() => called(`${pagePath(org, id)}/blocks`, BlocksParser));
}

export async function editPage(
  org: string,
  id: string,
  edit: Schemas["CoworkPageEdit"],
) {
  return reply(() =>
    called(`${pagePath(org, id)}/edits`, EditParser, send("POST", edit)),
  );
}

/** Keeps who a page is shared with, and whether only they reach it. */
export async function setPageShares(
  org: string,
  id: string,
  list: Schemas["CoworkShareList"],
) {
  const made = await reply(() =>
    called(
      `${cowork(org)}/nodes/${encodeURIComponent(Id.parse(id))}/sharing`,
      z.unknown(),
      send("PUT", list),
    ),
  );
  if (made.ok) redraw(org);
  return made;
}

/** Puts a page at a public link, or takes the link down. */
export async function publishPage(org: string, id: string, on: boolean) {
  const made = await reply(() =>
    called(
      `${cowork(org)}/nodes/${encodeURIComponent(Id.parse(id))}/publication`,
      z.unknown(),
      send(on ? "PUT" : "DELETE"),
    ),
  );
  if (made.ok) redraw(org);
  return made;
}

/** Who a page is shared with, read by the screens as they open it. */
export async function getSharing(org: string, id: string) {
  return reply(() =>
    called(
      `${cowork(org)}/nodes/${encodeURIComponent(Id.parse(id))}/sharing`,
      SharingParser,
    ),
  );
}

/**
 * Who manages a page, null where the server does not tell. The server asks
 * about each member it may be, so it is read for the share window alone.
 */
export async function getManagers(org: string, id: string) {
  return reply(async () => {
    const sharing = await called(
      `${cowork(org)}/nodes/${encodeURIComponent(Id.parse(id))}/sharing?managers=true`,
      SharingParser,
    );
    return sharing.managers
      ? { who: sharing.managers, partial: sharing.managersPartial }
      : null;
  });
}

/**
 * The pages whose title or body holds the words, the best first, those
 * below `under` alone where it is named.
 */
export async function searchPages(org: string, words: string, under?: string) {
  return reply(async () => {
    const found = await called(
      `${cowork(org)}/page-search?q=${encodeURIComponent(words)}${
        under ? `&under=${encodeURIComponent(Id.parse(under))}` : ""
      }`,
      PageListParser,
    );
    return found.pages;
  });
}
