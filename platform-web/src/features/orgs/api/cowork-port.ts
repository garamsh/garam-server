import { toMarkdown } from "@garam/design/cowork/editor/markdown.ts";
import type {
  Block,
  Grant,
  Page,
  Role,
  Value,
  Version,
  ViewType,
} from "@garam/design/cowork/port/model.ts";
import type {
  CommentPort,
  CoworkPort,
  Days,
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
import * as api from "./cowork-pages";
import { createTaskPort } from "./cowork-tasks";
import { inTime } from "./cowork-wait";

type Schemas = components["schemas"];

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

function taken<T>(reply: api.Reply<T>): T {
  if (reply.ok) return reply.value;
  throw new CoworkError(reply.message, reply.status);
}

// A screen's grant reaches the pages under its page too.
const shareDraft = ({ who, role }: Grant) => ({
  recipient: who,
  role,
  pageOnly: false,
});

/** How often an open page is read again for what others wrote. */
export const LIVE_MS = 5000;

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
  /** An empty page of a kind the screens' "new page" does not make. */
  createOfKind: (kind: "canvas" | "chat_room", after?: string) => Promise<Page>;
  /** The page as the server has it, kind and file included. */
  wire: (id: string) => WirePage | undefined;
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
  const reading = new Map<string, Promise<Page>>();
  const pages = new Map<string, WirePage>();
  const versions = new Map<string, Map<number, number>>();
  // What the screen was last given of each page, which a list read in
  // between does not move.
  const given = new Map<string, string>();

  const markOf = (wire: WirePage) =>
    `${wire.version} ${wire.commentsState?.revision}`;
  function told(page: Page) {
    given.set(page.id, markOf(pages.get(page.id)!));
    return page;
  }

  const titleOf = (id: string) => pages.get(id)?.title ?? "";

  function keep(wire: WirePage, order = 0): Page {
    // A list leaves the body out: what was read of it stays.
    let body = bodies.get(wire.id);
    if (wire.body !== undefined) {
      body = readBody(wire.body, body, wire.editor, titleOf);
      bodies.set(wire.id, body);
    }
    pages.set(wire.id, {
      ...wire,
      body: wire.body ?? pages.get(wire.id)?.body,
    });
    return readPage(wire, body, order, timeZone);
  }

  const keepList = (found: WirePage[]) =>
    inOrder(found).map(([wire, at]) => keep(wire, at));

  const read = (id: string) => {
    const found = api
      .getPage(org, id)
      .then((reply) => keep(taken(reply)))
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
    const found = taken(await api.listVersions(org, id));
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

  const port: WebCoworkPort = {
    ...createTaskPort(org),
    ...commentMethods({ org }),
    wire: (id) => pages.get(id),

    async listPages(parent, options) {
      return keepList(
        taken(
          await api.listPages(
            org,
            parent,
            options?.trashed ?? false,
            options?.withoutTasks,
          ),
        ),
      );
    },
    getPage: async (id) => told(await read(id)),
    async createPage(parent, after) {
      return keep(
        taken(
          await api.createPage(org, {
            ...(parent !== null && { parent }),
            ...(after !== undefined && { after }),
          }),
        ),
      );
    },
    async createOfKind(kind, after) {
      return keep(
        taken(
          await api.createPage(org, {
            kind,
            ...(after !== undefined && { after }),
          }),
        ),
      );
    },
    async changePage(id, change, version) {
      const written = change.blocks && keepStarts(change.blocks, titleOf);
      const made = taken(
        await api.changePage(org, id, {
          version,
          ...(change.title !== undefined && { title: change.title }),
          ...(written && { body: toMarkdown(written, titleOf) }),
        }),
      );
      // The person's lines are now the ones held, under their IDs.
      if (written) bodies.set(id, written);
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
        api.setPageProperties(org, id, { version, properties });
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
      const body =
        wire.kind === "page"
          ? toMarkdown(keepStarts(blocks, titleOf), titleOf)
          : wire.kind === "canvas"
            ? wire.body
            : undefined;
      const made = taken(
        await api.createPage(org, {
          ...(wire.parent !== undefined && { parent: wire.parent }),
          after: id,
          kind: wire.kind,
          title,
          ...(body !== undefined && { body }),
        }),
      );
      if (wire.kind !== "file" || !wire.file) return keep(made);
      return keep(
        taken(await api.copyPageFile(org, id, made.id, made.version)),
      );
    },
    async trashPage(id) {
      keep(taken(await api.trashPage(org, id)));
    },
    async restorePage(id) {
      keep(taken(await api.restorePage(org, id)));
    },
    async movePage(id, parent, after) {
      keep(
        taken(
          await api.movePage(org, id, {
            ...(parent !== null && { parent }),
            ...(after !== undefined && { after }),
          }),
        ),
      );
    },

    openLive(id, onChange) {
      let closed = false;
      let reading = false;
      const timer = setInterval(async () => {
        if (reading) return;
        reading = true;
        const reply = await inTime(api.getPage(org, id)).catch(() => undefined);
        reading = false;
        // A read that failed is read again at the next turn.
        if (closed || !reply?.ok) return;
        const wire = reply.value;
        // An answer older than what is held says nothing new.
        if (wire.version < (pages.get(id)?.version ?? 0)) return;
        if (markOf(wire) === given.get(id)) return;
        onChange(told(keep(wire)));
      }, LIVE_MS);
      return {
        close: () => {
          closed = true;
          clearInterval(timer);
        },
      };
    },

    async queryView(id, layout: ViewType, days?: Days) {
      const view = (await current(id)).sheet.views.find(
        (v) => v.layout === layout,
      );
      // A calendar is asked for the days it shows; until it has told
      // them, every page inside is listed.
      if (!view || (layout === "calendar" && !days)) {
        return keepList(taken(await api.listPages(org, id, false)));
      }
      const rows = taken(
        await api.queryView(org, id, view.id, {
          timeZone,
          ...(layout === "calendar" &&
            days && {
              from: wireTime(`${days.from}T00:00`, timeZone),
              to: wireTime(`${days.to}T23:59`, timeZone),
            }),
        }),
      );
      return rows.map((wire, at) => keep(wire, at));
    },

    async findPages(query): Promise<Named[]> {
      if (!query.trim()) return [];
      const found = taken(await api.searchPages(org, query.trim()));
      return found.slice(0, 8).map((wire) => {
        const where = wire.parent && titleOf(wire.parent);
        return { id: wire.id, name: wire.title, ...(where && { where }) };
      });
    },

    async roleOn(id): Promise<Role | null> {
      return (await current(id)).access.role;
    },
    async listShares(id) {
      const { shares } = taken(await api.getSharing(org, id));
      return shares.map((s) => ({ who: s.recipient, role: s.role }));
    },
    async setShares(id, grants) {
      taken(
        await api.setPageShares(org, id, {
          shares: grants.map(shareDraft),
        }),
      );
    },
    async sharing(id) {
      return taken(await api.getSharing(org, id));
    },
    async setSharing(id, grants, listedOnly) {
      taken(
        await api.setPageShares(org, id, {
          shares: grants.map(shareDraft),
          ...(listedOnly !== undefined && { listedOnly }),
        }),
      );
    },
    async publish(id, on) {
      taken(await api.publishPage(org, id, on));
    },

    async changeSheet(id, change) {
      const page = await read(id);
      const wire = await current(id);
      return told(
        keep(
          taken(
            await api.changeSheet(org, id, {
              version: page.version,
              sheet: change(wire.sheet),
            }),
          ),
        ),
      );
    },

    listVersions,
    async nameVersion(id, at, name) {
      taken(await api.nameVersion(org, id, await versionNumber(id, at), name));
    },
    async revertPage(id, at, options) {
      taken(
        await api.revertPage(org, id, {
          version: await versionNumber(id, at),
          ...(options?.tree && { under: true }),
        }),
      );
      return told(await read(id));
    },
    async takeBackChanges(id, who, since) {
      taken(
        await api.takeBackPageChanges(org, id, {
          principal: who,
          since: await versionNumber(id, since),
        }),
      );
      return told(await read(id));
    },

    async listBlocks(id) {
      return taken(await api.listPageBlocks(org, id));
    },
    async editPage(id, edit) {
      return taken(await api.editPage(org, id, edit));
    },
  };
  return port;
}
