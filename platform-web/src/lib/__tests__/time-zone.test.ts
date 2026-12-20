import { describe, expect, it, vi } from "vitest";

const jar = vi.hoisted(() => ({ value: undefined as string | undefined }));
vi.mock("next/headers", () => ({
  cookies: async () => ({
    get: () => (jar.value === undefined ? undefined : { value: jar.value }),
  }),
}));

import { isTimeZone } from "@/lib/time-zone";
import { readTimeZone } from "@/lib/time-zone-server";

describe("the reader's time zone", () => {
  it("is the zone the browser wrote", async () => {
    jar.value = "Asia/Seoul";
    expect(await readTimeZone()).toBe("Asia/Seoul");
  });

  it("is UTC until the browser wrote one, or where it wrote no zone", async () => {
    jar.value = undefined;
    expect(await readTimeZone()).toBe("UTC");
    jar.value = "Mars/Olympus";
    expect(await readTimeZone()).toBe("UTC");
  });

  it("knows a zone from a word", () => {
    expect(isTimeZone("Europe/Berlin")).toBe(true);
    expect(isTimeZone("")).toBe(false);
    expect(isTimeZone("not a zone")).toBe(false);
  });
});
