import { beforeEach, describe, expect, it, vi } from "vitest";

import { LOCALE_COOKIE } from "@/lib/locale";
import { setLocale } from "@/lib/set-locale";

const jar = vi.hoisted(() => ({ set: vi.fn(), delete: vi.fn() }));
vi.mock("next/headers", () => ({ cookies: async () => jar }));
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));

beforeEach(() => {
  jar.set.mockClear();
  jar.delete.mockClear();
});

describe("setLocale", () => {
  it("remembers a language the console speaks", async () => {
    await setLocale("ko");

    expect(jar.set).toHaveBeenCalledWith(
      LOCALE_COOKIE,
      "ko",
      expect.objectContaining({ path: "/", sameSite: "lax" }),
    );
  });

  it("forgets the choice for System, so the browser's language words it", async () => {
    await setLocale("system");

    expect(jar.delete).toHaveBeenCalledWith(LOCALE_COOKIE);
    expect(jar.set).not.toHaveBeenCalled();
  });

  it("remembers nothing else", async () => {
    await setLocale("fr");

    expect(jar.set).not.toHaveBeenCalled();
  });
});
