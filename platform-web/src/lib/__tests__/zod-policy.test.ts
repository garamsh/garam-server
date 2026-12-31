// @vitest-environment jsdom
import { afterEach, expect, it, vi } from "vitest";

// `src/instrumentation-client.ts` is the first of the console's own code
// a browser runs, before the page is drawn.
afterEach(() => {
  vi.unstubAllGlobals();
  vi.resetModules();
});

/** Reads an object with zod as a browser does, answering what it ran as code. */
async function read(first: () => Promise<unknown>) {
  const code = vi.fn();
  vi.resetModules();
  delete (globalThis as { __zod_globalConfig?: unknown }).__zod_globalConfig;
  vi.stubGlobal(
    "Function",
    new Proxy(Function, {
      construct(target, args) {
        code(...args);
        return Reflect.construct(target, args) as object;
      },
    }),
  );
  await first();
  const { z } = await import("zod");
  expect(z.object({ name: z.string() }).parse({ name: "a" })).toEqual({
    name: "a",
  });
  return code;
}

it("turns no string into code once the console's first file has run", async () => {
  expect(await read(async () => {})).toHaveBeenCalled();
  expect(
    await read(() => import("@/instrumentation-client")),
  ).not.toHaveBeenCalled();
});
