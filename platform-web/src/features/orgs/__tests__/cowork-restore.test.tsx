import "fake-indexeddb/auto";

import { locks } from "node:worker_threads";

import { dropAll, usePage } from "@garam/design/cowork/page/use-page.ts";
import type { CoworkPort } from "@garam/design/cowork/port/port.ts";
import { act, renderHook, waitFor } from "@testing-library/react";
import { expect, it, vi } from "vitest";

import { allRecords, inDb } from "../api/cowork-draft-db";
import { createDraftStore, sweepDrafts } from "../api/cowork-drafts";

const at = { page: "p", by: "me", type: "p" as const };

it("puts back from the browser what a closed tab never sent", async () => {
  // jsdom has no web locks; these are the ones Node gives a thread.
  vi.stubGlobal("navigator", { locks });
  vi.stubGlobal("fetch", async () =>
    Response.json({ key: btoa("k".repeat(32)) }),
  );
  await sweepDrafts("alice");

  let page = {
    id: at.page,
    title: "Plan",
    version: 3,
    blocks: [{ id: "a", type: at.type, text: "kept", by: at.by }],
  };
  let reachable = false;
  const changePage = vi.fn(async (_: string, change: object) => {
    if (!reachable) throw Object.assign(new Error("offline"), { status: 0 });
    page = { ...page, ...change, version: page.version + 1 };
    return structuredClone(page);
  });
  const tab = () =>
    ({
      drafts: createDraftStore("alice", "acme"),
      getPage: async () => structuredClone(page),
      roleOn: async () => "edit",
      listShares: async () => [],
      openLive: () => ({ close: () => {} }),
      changePage,
    }) as unknown as CoworkPort;
  const lines = () => page.blocks.map((b) => b.text);

  const first = tab();
  const one = renderHook(() => usePage(first, at.page));
  await waitFor(() => expect(one.result.current.page).not.toBeNull());
  act(() =>
    one.result.current.setBlocks([
      ...page.blocks,
      { id: "b", type: at.type, text: "typed offline", by: at.by },
    ]),
  );
  await waitFor(async () => expect(await inDb(allRecords)).toHaveLength(1));
  // The tab goes: it writes no more and its locks come free.
  one.unmount();
  dropAll(first);
  const channel = new BroadcastChannel("garam-cowork-drafts");
  channel.postMessage({ account: null });
  channel.close();
  await waitFor(async () => expect((await locks.query()).held).toEqual([]));
  expect(lines()).toEqual(["kept"]);

  reachable = true;
  const second = tab();
  renderHook(() => usePage(second, at.page));

  await waitFor(() => expect(lines()).toEqual(["kept", "typed offline"]));
  await waitFor(async () => expect(await inDb(allRecords)).toEqual([]));
});
