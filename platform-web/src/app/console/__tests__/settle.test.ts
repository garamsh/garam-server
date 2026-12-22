import { afterEach, describe, expect, it, vi } from "vitest";

import { settle } from "@/app/console/_components/read-chats";
import {
  GaramApiError,
  GaramContractError,
  GaramUnreachableError,
} from "@/lib/garam";

afterEach(() => vi.restoreAllMocks());

/** What settling a read that threw `error` wrote to the log. */
async function logged(error: unknown): Promise<unknown[][]> {
  const log = vi.spyOn(console, "error").mockImplementation(() => {});
  await expect(settle(Promise.reject(error))).resolves.toBeNull();
  return log.mock.calls;
}

describe("a read a page goes on without", () => {
  it("is logged by its status and kind, without what the platform said", async () => {
    expect(
      await logged(new GaramApiError(500, "secret words", "internal")),
    ).toEqual([["a read failed: 500 internal"]]);
  });

  it("is logged by its route where the answer broke the contract, without the answer", async () => {
    const calls = await logged(
      new GaramContractError("/orgs/acme/chat", {
        cause: new Error("secret words"),
      }),
    );
    expect(calls).toEqual([
      [
        "a read failed: the garam API answered /orgs/acme/chat outside its specification",
      ],
    ]);
  });

  it("is logged where garam was not reached", async () => {
    expect(await logged(new GaramUnreachableError())).toEqual([
      ["a read failed: the garam API could not be reached"],
    ]);
  });

  it("is logged whole where it is the console's own bug", async () => {
    const bug = new TypeError("x is not a function");
    expect(await logged(bug)).toEqual([["a read failed:", bug]]);
  });
});
