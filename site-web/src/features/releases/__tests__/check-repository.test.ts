import { http, HttpResponse } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { server } from "@/testing/setup";

import { REPOSITORY_PROBE_URL } from "../repository";

/** A module of its own per test, so no test reads another's answer. */
async function isPublished() {
  const { isRepositoryPublished } = await import("../api/check-repository");
  return isRepositoryPublished;
}

/** Answers the probe with each response in turn, the last one kept. */
function answer(...responses: (() => Response)[]) {
  let asked = 0;
  server.use(
    http.get(REPOSITORY_PROBE_URL, () => {
      const next = responses[Math.min(asked, responses.length - 1)];
      asked += 1;
      return next!();
    }),
  );
  return () => asked;
}

const there = () => new HttpResponse("[garam]");
const absent = () => new HttpResponse(null, { status: 404 });

describe("isRepositoryPublished", () => {
  beforeEach(() => {
    vi.resetModules();
    vi.useFakeTimers({ toFake: ["Date"] });
  });
  afterEach(() => vi.useRealTimers());

  it.each([
    ["a 200", there, true],
    ["a 404", absent, false],
    ["an unreachable storage", () => HttpResponse.error(), false],
  ])("reads %s", async (_, response, published) => {
    answer(response);

    expect(await (await isPublished())()).toBe(published);
  });

  it("keeps an answer for five minutes, then asks again", async () => {
    const asked = answer(absent, there);
    const check = await isPublished();

    expect(await check()).toBe(false);
    vi.advanceTimersByTime(5 * 60 * 1000 - 1);
    expect(await check()).toBe(false);
    expect(asked()).toBe(1);
    vi.advanceTimersByTime(1);
    expect(await check()).toBe(true);
    expect(asked()).toBe(2);
  });
});
