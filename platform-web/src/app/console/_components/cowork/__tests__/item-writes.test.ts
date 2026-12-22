import { describe, expect, it } from "vitest";

import { createItemWrites } from "@/app/console/_components/cowork/item-writes";
import type { WebCoworkPort } from "@/features/orgs/actions";

/** A port whose title writes are let through one at a time. */
function held() {
  const sent: { title: string; version: number }[] = [];
  const open: (() => void)[] = [];
  let version = 1;
  const port = {
    wire: () => ({ version }),
    changePage: (_id: string, change: { title: string }, at: number) => {
      sent.push({ title: change.title, version: at });
      return new Promise<void>((done) =>
        open.push(() => {
          version++;
          done();
        }),
      );
    },
  } as unknown as WebCoworkPort;
  return { port, sent, open };
}

const turn = () => new Promise((done) => setTimeout(done));

describe("writes to the pages listed inside one", () => {
  it("joins what is typed while a title is out, over the version answered", async () => {
    const { port, sent, open } = held();
    const writes = createItemWrites(port);

    void writes.title("p", "a", 1);
    await turn();
    void writes.title("p", "ab", 1);
    const last = writes.title("p", "abc", 1);
    await turn();
    expect(sent).toEqual([{ title: "a", version: 1 }]);
    expect(writes.pendingTitle("p")).toBe("abc");

    open[0]!();
    await turn();
    expect(sent).toEqual([
      { title: "a", version: 1 },
      { title: "abc", version: 2 },
    ]);
    open[1]!();
    await last;
    expect(writes.pendingTitle("p")).toBeUndefined();
  });
});
