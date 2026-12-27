import { toMarkdown } from "@garam/design/cowork/editor/markdown.ts";
import type {
  Managers,
  Block,
  Grant,
  Page,
  Role,
  Value,
  Version,
  ViewSort,
  ViewType,
} from "@garam/design/cowork/port/model.ts";
import type {
  CommentPort,
  CoworkPort,
  Named,
  TaskPort,
} from "@garam/design/cowork/port/port.ts";
import type { components } from "@garam/platform-sdk-ts/api";

import { keepStarts, readBody } from "./cowork-body";
import { commentMethods } from "./cowork-comments";
import {
  inOrder,
  readPage,
  readVersion,
  wireTime,
  type WirePage,
  type WireSheet,
  writeValue,
} from "./cowork-model";
import { ordering } from "./cowork-order";
import * as actions from "./cowork-pages";
import * as reads from "./cowork-reads";
import { followPage } from "./cowork-stream";
import { createTaskPort } from "./cowork-tasks";
import { inTime } from "./cowork-wait";

type Schemas = components["schemas"];

const writes = ordering(actions);

/** A refusal or an outage, in the sentence the person reads. */
export class CoworkError extends Error {
  constructor(
    message: string,
    readonly status: number,
  ) {
    super(message);
    this.name = "CoworkError";
  }
}

function taken<T>(reply: actions.Reply<T>): T {
  if (reply.ok) return reply.value;
  throw new CoworkError(reply.message, reply.status);
}

// How long a page's own access is taken as last read: the screen and
// the list column ask for the same pages, again with every read of the
// tree.
const SHARING_KEPT_MS = 60_000;

/** How often an open page is read again for what others wrote. */
export const LIVE_MS = 5000;
// How many of those turns pass between two reads of a followed page.
const COMMENTS_TURNS = 3;

// The facts of a page a folder's list is ordered by, as the server names
// them. Its own order is no sort.
const SORTS = {
  title: "title",
  changed: ".changed",
  type: ".type",
  size: ".size",
} as const;
const sortKey = (sort: ViewSort | undefined) =>
  sort && sort.by !== "order"
    ? {
        property: SORTS[sort.by],
        direction: sort.desc ? ("descending" as const) : ("ascending" as const),
      }
    : undefined;

/**
 * What the console asks of the server beyond the shared screens' port:
 * the sheet, the narrowing of access, the public link, and the lines a
 * bot's edit names.
 */
export interface WebCoworkPort
  extends
    Omit<CoworkPort, keyof TaskPort | keyof CommentPort>,
    // Going to a task's page or a conversation is the screen's to do.
    Omit<TaskPort, "openTask">,
    Omit<CommentPort, "openComment"> {
  /** Changes what a page says of its children, over its version. */
  changeSheet: (
    id: string,
    change: (sheet: WireSheet) => WireSheet,
  ) => Promise<Page>;
  sharing: (id: string) => Promise<Schemas["CoworkSharing"]>;
  /** Who manages a page, null where the server does not tell. */
  managers: (id: string) => Promise<Managers | null>;
  setSharing: (
    id: string,
    grants: Grant[],
    listedOnly?: boolean,
  ) => Promise<void>;
  publish: (id: string, on: boolean) => Promise<void>;
  listBlocks: (id: string) => Promise<Schemas["CoworkPageBlocks"]>;
  editPage: (
    id: string,
    edit: Schemas["CoworkPageEdit"],
  ) => Promise<Schemas["CoworkPageEditAnswer"]>;
  /**
   * A copy beside the page, of its kind: its lines, its canvas or its
   * file.
   */
  duplicatePage: (id: string, title: string, blocks: Block[]) => Promise<Page>;
  /** Who the page is shared with as the server has it now, not as kept. */
  sharesNow: (id: string) => Promise<Schemas["CoworkSharing"]["shares"]>;
  /** The organization's templates, by title, without their lines. */
  templates: () => Promise<Page[]>;
  /** A new template holding what the page holds (ADR-0436). */
  saveTemplate: (from: string) => Promise<Page>;
  /** A new page holding what the template holds. */
  startTemplate: (
    template: string,
    parent: string | null,
    after: string,
  ) => Promise<Page>;
  /** An empty page of a kind the screens' "new page" does not make. */
  createOfKind: (kind: "canvas" | "chat_room", after?: string) => Promise<Page>;
  /** What a move would change, asked before it is made. */
  previewMove: (
    id: string,
    parent: string | null,
    after?: string,
  ) => Promise<Schemas["CoworkPageMovePreview"]>;
  /** The page as the server has it, kind and file included. */
  wire: (id: string) => WirePage | undefined;
  /**
   * The last body read of the page `id`, with the version it was read at.
   * A list moves `wire`'s version on and leaves the body it has, so only
   * this pair says what an edit is written over.
   */
  written: (id: string) => { body: string; version: number } | undefined;
  /**
   * Takes the page a screen is about to open, so that the opening is
   * answered from what this tab holds, without asking the server, which
   * is asked right after. A page this tab was refused is not taken.
   */
  recall: (opened: WirePage) => void;
  /** Takes who the page is shared with, as the screen was given it. */
  seedSharing: (id: string, sharing: Schemas["CoworkSharing"]) => void;
  /**
   * Drops what was read through the port, save of the pages `writing`
   * names, whose lines an unkept write is put onto.
   */
  forgetReads: (writing: (id: string) => boolean) => void;
}

/**
 * The shared Cowork screens' door for one organization (ADR-0370). It
 * holds what the screens' shapes have no room for: each page's markdown
 * lines, the version a value is written over and the number of each
 * version by its time.
 */
export function createCoworkPort(
  org: string,
  { timeZone }: { timeZone: string },
): WebCoworkPort {
  const bodies = new Map<string, Block[]>();
  const bodiesRead = new Map<string, { body: string; version: number }>();
  const reading = new Map<string, Promise<Page>>();
  const pages = new Map<string, WirePage>();
  const versions = new Map<string, Map<number, number>>();
  // What the screen was last given of each page, which a list read in
  // between does not move.
  const given = new Map<string, string>();

  const markOf = (wire: WirePage) =>
    `${wire.version} ${wire.commentsState?.revision} ${wire.access.role}`;
  // Each title as the person last typed it. The server keeps one without
  // the spaces around it, and the screen would draw that over the space
  // just typed and lose the caret.
  const typed = new Map<string, string>();
  function told(page: Page) {
    given.set(page.id, markOf(pages.get(page.id)!));
    const title = typed.get(page.id);
    return title?.trim() === page.title ? { ...page, title } : page;
  }

  const shared = new Map<
    string,
    { at: number; found: Promise<Schemas["CoworkSharing"]> }
  >();

  const titleOf = (id: string) => pages.get(id)?.title ?? "";
  // The pages the next opening of which is answered from what is held,
  // and those of them the server is yet to be asked of.
  const instant = new Set<string>();
  const behind = new Set<string>();
  // The pages this tab was refused. A screen drawn earlier still holds
  // their lines, and is not taken up.
  const refused = new Set<string>();

  // Reads can be answered out of order: an older version than the one
  // held says nothing new. It is taken only for a body where none is
  // held, so that the version and the body written over it agree.
  const stale = (wire: WirePage) =>
    wire.version < (pages.get(wire.id)?.version ?? 0) &&
    (wire.body === undefined || bodies.has(wire.id));

  function keep(wire: WirePage, order = 0): Page {
    if (stale(wire)) {
      return readPage(
        pages.get(wire.id)!,
        bodies.get(wire.id),
        order,
        timeZone,
      );
    }
    // A list leaves the body out: what was read of it stays.
    let body = bodies.get(wire.id);
    if (wire.body !== undefined) {
      body = readBody(wire.body, body, wire.editor, titleOf);
      bodies.set(wire.id, body);
      bodiesRead.set(wire.id, { body: wire.body, version: wire.version });
    }
    pages.set(wire.id, {
      ...wire,
      body: wire.body ?? pages.get(wire.id)?.body,
    });
    return readPage(wire, body, order, timeZone);
  }

  const keepList = (found: WirePage[]) =>
    inOrder(found).map(([wire, at]) => keep(wire, at));

  // Nothing is kept of a page the person may no longer read.
  const forget = (id: string) => {
    bodies.delete(id);
    bodiesRead.delete(id);
    pages.delete(id);
    versions.delete(id);
    shared.delete(id);
    given.delete(id);
    typed.delete(id);
    instant.delete(id);
    behind.delete(id);
  };
  const lost = (id: string) => {
    forget(id);
    refused.add(id);
  };
  // What a read answers for a page that is not the person's to read, or
  // is not there. Any other failure may pass.
  const gone = (status: number) => status === 403 || status === 404;

  // One page read whole: a body it leaves out is an empty one, and not
  // one a list left out.
  const whole = (wire: WirePage) => {
    refused.delete(wire.id);
    return keep({ ...wire, body: wire.body ?? "" });
  };

  const read = (id: string) => {
    const found = reads
      .getPage(org, id)
      .then((reply) => {
        if (!reply.ok && gone(reply.status)) lost(id);
        return whole(taken(reply));
      })
      .finally(() => reading.delete(id));
    reading.set(id, found);
    return found;
  };
  // A read under way is waited for, so what is asked beside it is
  // answered from that read and not from an earlier one.
  const current = async (id: string) => {
    if (reading.has(id) || !pages.has(id)) await (reading.get(id) ?? read(id));
    return pages.get(id)!;
  };

  async function versionNumber(id: string, at: number) {
    if (!versions.get(id)?.has(at)) await listVersions(id);
    const found = versions.get(id)?.get(at);
    if (found === undefined) {
      throw new CoworkError("That version is no longer kept.", 404);
    }
    return found;
  }

  async function listVersions(id: string): Promise<Version[]> {
    const found = taken(await reads.listVersions(org, id));
    versions.set(id, new Map(found.map((v) => [Date.parse(v.at), v.version])));
    // The oldest first, so that a line keeps its ID from one version to
    // the next and on to the page as it stands.
    let body: Block[] | undefined;
    const read: Version[] = [];
    for (const v of [...found].reverse()) {
      body = readBody(v.body ?? "", body, v.editor, titleOf);
      read.push(readVersion(v, body, timeZone));
    }
    return read.reverse();
  }

  function sharingOf(id: string) {
    const kept = shared.get(id);
    if (kept && Date.now() - kept.at < SHARING_KEPT_MS) return kept.found;
    const found = reads.getSharing(org, id).then(taken);
    shared.set(id, { at: Date.now(), found });
    // A read that failed is asked again.
    found.catch(() => shared.delete(id));
    return found;
  }

  // The screens' grant says nothing of whether it stops at its page, so
  // what the server holds of that is sent back. Managing reaches the
  // pages under.
  async function writeShares(
    id: string,
    grants: Grant[],
    listedOnly?: boolean,
  ) {
    const { shares } = taken(await reads.getSharing(org, id));
    const held = new Map(shares.map((s) => [s.recipient, s.pageOnly]));
    shared.clear();
    taken(
      await writes.setPageShares(org, id, {
        shares: grants.map(({ who, role }) => ({
          recipient: who,
          role,
          pageOnly: role !== "manage" && (held.get(who) ?? false),
        })),
        ...(listedOnly !== undefined && { listedOnly }),
      }),
    );
    shared.clear();
  }

  const changeSheet: WebCoworkPort["changeSheet"] = async (id, change) => {
    const page = await read(id);
    const wire = await current(id);
    return told(
      keep(
        taken(
          await writes.changeSheet(org, id, {
            version: page.version,
            sheet: change(wire.sheet),
          }),
        ),
      ),
    );
  };
  // A server that knows no folders answers a sheet without the mark; the
  // page it made or changed stays.
  const marked = (page: Page, on: boolean) => {
    if (on && pages.get(page.id)?.sheet.folder !== true) {
      throw Object.assign(new Error("no folders"), {
        code: "cowork.folder_unknown",
      });
    }
    return page;
  };

  const port: WebCoworkPort = {
    ...createTaskPort(org),
    ...commentMethods({ org }),
    written: (id) => bodiesRead.get(id),
    wire: (id) => pages.get(id),
    recall(opened) {
      const { id } = opened;
      if (refused.has(id)) return;
      if (!bodies.has(id) || opened.version >= pages.get(id)!.version) {
        whole(opened);
      }
      instant.add(id);
    },
    seedSharing(id, sharing) {
      shared.set(id, { at: Date.now(), found: Promise.resolve(sharing) });
    },
    forgetReads(writing) {
      for (const id of [...pages.keys()]) if (!writing(id)) forget(id);
      shared.clear();
    },

    async listPages(parent, options) {
      return keepList(
        taken(
          await reads.listPages(
            org,
            parent,
            options?.trashed ?? false,
            options?.withoutTasks,
          ),
        ),
      );
    },
    async getPage(id) {
      if (!instant.delete(id) || !pages.has(id) || !bodies.has(id)) {
        return told(await read(id));
      }
      behind.add(id);
      return told(readPage(pages.get(id)!, bodies.get(id), 0, timeZone));
    },
    async createPage(parent, after, options) {
      const made = keep(
        taken(
          await writes.createPage(org, {
            ...(parent !== null && { parent }),
            ...(after !== undefined && { after }),
            ...(options?.folder && { folder: true }),
          }),
        ),
      );
      return options?.folder ? marked(made, true) : made;
    },
    async setFolder(id, on) {
      return marked(
        await changeSheet(id, (sheet) => ({ ...sheet, folder: on })),
        on,
      );
    },
    async createOfKind(kind, after) {
      return keep(
        taken(
          await writes.createPage(org, {
            kind,
            ...(after !== undefined && { after }),
          }),
        ),
      );
    },
    async sharesNow(id) {
      shared.delete(id);
      return (await sharingOf(id)).shares;
    },
    async templates() {
      // The server orders them by title, which `inOrder` would undo.
      return taken(await reads.listTemplates(org)).map((wire) => keep(wire));
    },
    async saveTemplate(from) {
      return keep(taken(await writes.createPage(org, { templateOf: from })));
    },
    async startTemplate(template, parent, after) {
      return keep(
        taken(
          await writes.createPage(org, {
            fromTemplate: template,
            ...(parent !== null && { parent }),
            after,
          }),
        ),
      );
    },
    async changePage(id, change, version) {
      const written = change.blocks && keepStarts(change.blocks, titleOf);
      const body = written && toMarkdown(written, titleOf);
      const held = pages.get(id);
      // The server refuses a write that changes nothing, as a space typed
      // after the title does: it is not sent.
      const kept =
        held?.version === version &&
        (change.title === undefined || change.title.trim() === held.title) &&
        (body === undefined || body === held.body);
      const made = kept
        ? held
        : taken(
            await writes.changePage(org, id, {
              version,
              ...(change.title !== undefined && { title: change.title }),
              ...(body !== undefined && { body }),
            }),
          );
      // The person's lines are now the ones held, under their IDs.
      if (written) bodies.set(id, written);
      if (change.title !== undefined) typed.set(id, change.title);
      return told(keep(made));
    },
    async setPageValues(id, values: Record<string, Value | null>) {
      const properties = Object.fromEntries(
        Object.entries(values).map(([prop, value]) => [
          prop,
          writeValue(value, timeZone),
        ]),
      );
      const send = async (version: number) =>
        writes.setPageProperties(org, id, { version, properties });
      let made = await send((await current(id)).version);
      // A value names its own property, so it is written again over a
      // page another write moved on.
      if (!made.ok && made.status === 409) {
        await read(id);
        made = await send((await current(id)).version);
      }
      return told(keep(taken(made)));
    },
    async duplicatePage(id, title, blocks) {
      const wire = await current(id);
      // A copy would hold none of the file's bytes (ADR-0388).
      if (wire.kind === "file") {
        throw new Error("a file page is not duplicated");
      }
      const body =
        wire.kind === "page"
          ? toMarkdown(keepStarts(blocks, titleOf), titleOf)
          : wire.kind === "canvas"
            ? wire.body
            : undefined;
      const made = taken(
        await writes.createPage(org, {
          ...(wire.parent !== undefined && { parent: wire.parent }),
          after: id,
          kind: wire.kind,
          title,
          ...(body !== undefined && { body }),
        }),
      );
      const copy = keep(made);
      // The page's own definitions go with it, and their values; what
      // its parent defines the copy has from there.
      const own = wire.sheet.ownProperties;
      if (!own?.length) return copy;
      const sheeted = await changeSheet(made.id, (sheet) => ({
        ...sheet,
        ownProperties: own,
      }));
      const properties = Object.fromEntries(
        Object.entries(wire.properties).filter(([prop]) =>
          own.some((d) => d.id === prop),
        ),
      );
      if (!Object.keys(properties).length) return sheeted;
      return keep(
        taken(
          await writes.setPageProperties(org, made.id, {
            version: sheeted.version,
            properties,
          }),
        ),
      );
    },
    async trashPage(id) {
      keep(taken(await writes.trashPage(org, id)));
    },
    async restorePage(id) {
      keep(taken(await writes.restorePage(org, id)));
    },
    async previewMove(id, parent, after) {
      return taken(
        await writes.previewMove(org, id, {
          ...(parent !== null && { parent }),
          ...(after !== undefined && { after }),
        }),
      );
    },
    async movePage(id, parent, after, confirmed) {
      shared.clear();
      keep(
        taken(
          await writes.movePage(org, id, {
            ...(parent !== null && { parent }),
            ...(after !== undefined && { after }),
            ...(confirmed !== undefined && { confirmed }),
          }),
        ),
      );
    },

    openLive(id, onChange, onLost) {
      let closed = false;
      let reading = false;
      // A write was told of while the page was being read.
      let again = false;
      let streaming = false;
      let unread = 0;
      // A hidden tab has nobody to show the page to, and reads again as
      // soon as it is shown.
      const turn = async () => {
        if (closed || document.hidden) return;
        if (reading) {
          again = true;
          return;
        }
        reading = true;
        unread = 0;
        const reply = await inTime(reads.getPage(org, id)).catch(
          () => undefined,
        );
        reading = false;
        if (closed) return;
        if (reply) heard(reply);
        if (again) {
          again = false;
          void turn();
        }
      };
      const heard = (reply: actions.Reply<WirePage>) => {
        if (!reply.ok) {
          // A read that only failed is read again at the next turn.
          if (!gone(reply.status)) return;
          close();
          lost(id);
          onLost?.(new CoworkError(reply.message, reply.status));
          return;
        }
        const wire = reply.value;
        // An answer older than what is held says nothing new.
        if (wire.version < (pages.get(id)?.version ?? 0)) return;
        if (markOf(wire) === given.get(id)) return;
        onChange(told(whole(wire)));
      };
      // Without the stream the page is read on every turn. With it, only
      // for what the stream does not tell of, a comment among them.
      const timer = setInterval(() => {
        if (streaming && ++unread < COMMENTS_TURNS) return;
        void turn();
      }, LIVE_MS);
      const shown = () => void turn();
      document.addEventListener("visibilitychange", shown);
      const close = () => {
        closed = true;
        clearInterval(timer);
        document.removeEventListener("visibilitychange", shown);
        stream.close();
      };
      // An opening answered from what was held is read at once.
      if (behind.delete(id)) void turn();
      const stream = followPage(org, id, {
        opened: () => {
          streaming = true;
          void turn();
        },
        wrote: () => void turn(),
        // What ended it may be that the page is no longer theirs.
        ended: () => {
          streaming = false;
          void turn();
        },
      });
      return { close };
    },

    // A list is read one answer at a time, `next` naming the one that
    // follows. A calendar draws its days whole, so all of them are read.
    async queryView(id, layout: ViewType, options) {
      const days = options?.days;
      const sort = sortKey(options?.sort);
      const { views } = (await current(id)).sheet;
      // Any view that is no calendar answers an order of its own.
      const view =
        views.find((v) => v.layout === layout) ??
        (sort && views.find((v) => v.layout !== "calendar"));
      if (layout === "calendar") {
        // Until it has told its days, every page inside is listed.
        if (!view || !days) {
          return {
            pages: keepList(taken(await reads.listPages(org, id, false))),
          };
        }
        const rows: WirePage[] = [];
        let pageToken: string | undefined;
        do {
          const found = taken(
            await reads.queryView(org, id, view.id, {
              timeZone,
              from: wireTime(`${days.from}T00:00`, timeZone),
              to: wireTime(`${days.to}T23:59`, timeZone),
              ...(pageToken !== undefined && { pageToken }),
            }),
          );
          rows.push(...found.pages);
          pageToken = found.nextPageToken;
        } while (pageToken !== undefined);
        return { pages: rows.map((wire, at) => keep(wire, at)) };
      }
      const after = options?.after;
      const found = taken(
        view
          ? await reads.queryView(org, id, view.id, {
              timeZone,
              // A view borrowed for its order hides no row of this one.
              ...(view.layout !== layout && { filter: [] }),
              ...(sort && { sort: [sort] }),
              ...(after !== undefined && { pageToken: after }),
            })
          : await reads.listChildren(org, id, after),
      );
      return {
        pages: view
          ? found.pages.map((wire, at) => keep(wire, at))
          : keepList(found.pages),
        next: found.nextPageToken,
      };
    },

    async findPages(query): Promise<Named[]> {
      if (!query.trim()) return [];
      const found = taken(await actions.searchPages(org, query.trim()));
      return found.slice(0, 8).map((wire) => {
        const where = wire.parent && titleOf(wire.parent);
        return { id: wire.id, name: wire.title, ...(where && { where }) };
      });
    },

    async searchUnder(under, query): Promise<Named[]> {
      const found = taken(await actions.searchPages(org, query.trim(), under));
      return found.map((wire) => {
        const parent = wire.parent !== under && wire.parent;
        const where = parent ? titleOf(parent) : undefined;
        return {
          id: wire.id,
          name: wire.title,
          ...(where && { where }),
          ...(wire.kind === "file" && { file: true }),
        };
      });
    },

    async roleOn(id): Promise<Role | null> {
      return (await current(id)).access.role;
    },
    async listShares(id) {
      // An opening that waits for nothing does not wait for this: the
      // screen reads the grants once they are here.
      if (instant.has(id) && !shared.has(id)) {
        throw new CoworkError("The sharing is not read yet.", 0);
      }
      const { shares } = await sharingOf(id);
      return shares.map((s) => ({ who: s.recipient, role: s.role }));
    },
    setShares: writeShares,
    sharing: sharingOf,
    async managers(id) {
      return taken(await reads.getManagers(org, id));
    },
    setSharing: writeShares,
    async publish(id, on) {
      taken(await writes.publishPage(org, id, on));
    },

    changeSheet,

    listVersions,
    async nameVersion(id, at, name) {
      taken(
        await writes.nameVersion(org, id, await versionNumber(id, at), name),
      );
    },
    async revertPage(id, at, options) {
      taken(
        await writes.revertPage(org, id, {
          version: await versionNumber(id, at),
          ...(options?.tree && { under: true }),
        }),
      );
      return told(await read(id));
    },
    async takeBackChanges(id, who, since) {
      taken(
        await writes.takeBackPageChanges(org, id, {
          principal: who,
          since: await versionNumber(id, since),
        }),
      );
      return told(await read(id));
    },

    async listBlocks(id) {
      return taken(await reads.listPageBlocks(org, id));
    },
    async editPage(id, edit) {
      return taken(await writes.editPage(org, id, edit));
    },
  };
  return port;
}
