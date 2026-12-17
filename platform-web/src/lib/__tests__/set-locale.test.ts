import { beforeEach, describe, expect, it, vi } from "vitest";

import { LOCALE_COOKIE } from "@/lib/locale";
import { setLocale } from "@/lib/set-locale";

const jar = vi.hoisted(() => ({ set: vi.fn() }));
vi.mock("next/headers", () => ({ cookies: async () => jar }));
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));

beforeEach(() => jar.set.mockClear());

describe("setLocale", () => {
  it("remembers a language the console speaks", async () => {
    await setLocale("ko");

    expect(jar.set).toHaveBeenCalledWith(
      LOCALE_COOKIE,
      "ko",
      expect.objectContaining({ path: "/", sameSite: "lax" }),
    );
  });

  it("remembers nothing else", async () => {
    await setLocale("fr");

    expect(jar.set).not.toHaveBeenCalled();
  });
});
