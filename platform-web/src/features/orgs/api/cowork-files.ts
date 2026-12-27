import type {
  FileAbout,
  FilePort,
  FileRefusal,
  Upload,
} from "@garam/design/cowork/files/port.ts";
import type { CoworkPort } from "@garam/design/cowork/port/port.ts";
import type { components } from "@garam/platform-sdk-ts/api";

import type { WirePage } from "./cowork-model";
import * as reads from "./cowork-reads";
import { replyStore } from "./cowork-unsent";

type Schemas = components["schemas"];

const refused = (
  status: number,
  said: Partial<Schemas["Error"]>,
  // The `Retry-After` header: seconds, where the server says to send later.
  later?: string | null,
): FileRefusal => {
  const returnsAt = said.returnsAt && Date.parse(said.returnsAt);
  return Object.assign(new Error(said.detail ?? `refused: ${status}`), {
    status,
    ...(said.reason && { code: said.reason }),
    ...(said.limit !== undefined && { limit: said.limit }),
    ...(said.left !== undefined && { left: said.left }),
    ...(said.returning !== undefined && { returning: said.returning }),
    ...(returnsAt && { returnsAt }),
    ...(Number(later) > 0 && { retryAfter: Number(later) * 1000 }),
  });
};

const about = (page: WirePage): FileAbout | null =>
  page.kind === "file" && page.file
    ? {
        page: page.id,
        name: page.file.name || page.title,
        type: page.file.mediaType,
        size: page.file.bytes,
        version: page.version,
      }
    : null;

const upload = (made: Schemas["CoworkUpload"]): Upload => ({
  id: made.id,
  size: made.size,
  partSize: made.partSize,
  parts: made.parts,
});

// The console's origin answers garam's API under `/api` (proxy.ts).
const cowork = (org: string) =>
  `/api/v1/orgs/${encodeURIComponent(org)}/cowork`;

/** Where the browser reads a page's file, and any range of it. */
export const fileAddress = (org: string, page: string) =>
  `${cowork(org)}/nodes/${encodeURIComponent(page)}/file`;

/**
 * The shared screens' door to one organization's files (ADR-0387
 * decision 5): the bytes and the uploads straight to garam, since a part
 * of a file is more than a Server Action takes, and the pages over the
 * console's port.
 */
export function createFilePort(
  org: string,
  pages: Pick<CoworkPort, "movePage">,
): FilePort {
  const send = async (path: string, init?: RequestInit) => {
    const answer = await fetch(`${cowork(org)}/${path}`, init);
    if (!answer.ok) {
      throw refused(
        answer.status,
        await answer.json().catch(() => ({})),
        answer.headers.get("retry-after"),
      );
    }
    return answer;
  };
  const read = async <T>(path: string, init?: RequestInit) =>
    (await (await send(path, init)).json()) as T;
  const id = encodeURIComponent;
  const fileOf = async (page: string) => {
    const reply = await reads.getPage(org, page);
    if (!reply.ok) throw refused(reply.status, { detail: reply.message });
    return about(reply.value);
  };

  return {
    ...replyStore,
    about: fileOf,
    readAddress: async (page) => fileAddress(org, page),
    async download(page) {
      // A link says nothing of a refusal, so the file is asked for first.
      if (!(await fileOf(page))) throw refused(404, {});
      const link = document.createElement("a");
      link.href = fileAddress(org, page);
      link.download = "";
      link.click();
    },
    async room() {
      const { files } = await read<Schemas["CoworkUsage"]>("usage");
      if (!files) {
        return { usable: false, fileLimit: 0, left: 0, returning: 0 };
      }
      return {
        usable: files.available,
        fileLimit: files.fileLimit,
        left: Math.max(
          0,
          files.limit - files.used - files.reserved - files.returning,
        ),
        returning: files.returning,
        ...(files.returnsAt && { returnsAt: Date.parse(files.returnsAt) }),
      };
    },
    async listChildren(parent) {
      // The screens name the top by an empty ID.
      const reply = await reads.listPages(org, parent || null, false);
      if (!reply.ok) throw refused(reply.status, { detail: reply.message });
      return reply.value.map((page) => page.id);
    },
    // Without a sibling the page goes first.
    movePage: (page, parent, after) =>
      pages.movePage(page, parent, after || undefined),
    startUpload: async ({ name, size, target }) => {
      // A file at the top goes under no page.
      const to = "parent" in target && !target.parent ? {} : (target as object);
      return upload(
        await read<Schemas["CoworkUpload"]>("uploads", {
          method: "POST",
          headers: { "content-type": "application/json" },
          body: JSON.stringify({ name, size, ...to }),
        }),
      );
    },
    async putPart(upload, part, bytes, signal) {
      await send(`uploads/${id(upload)}/parts/${part}`, {
        method: "PUT",
        headers: { "content-type": "application/octet-stream" },
        body: bytes,
        signal,
      });
    },
    getUpload: async (made) =>
      upload(await read<Schemas["CoworkUpload"]>(`uploads/${id(made)}`)),
    async finishUpload(made) {
      const page = await read<WirePage>(`uploads/${id(made)}/finish`, {
        method: "POST",
      });
      const kept = about(page);
      if (!kept) throw refused(502, {});
      return kept;
    },
    async cancelUpload(made) {
      await send(`uploads/${id(made)}`, { method: "DELETE" });
    },
  };
}
