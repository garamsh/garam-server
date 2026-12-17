import { describe, expect, it } from "vitest";

import { resolveLocale } from "@/lib/locale";

describe("resolveLocale", () => {
  it("takes the first language it words itself in", () => {
    expect(resolveLocale(null, "ko-KR,ko;q=0.9,en;q=0.8")).toBe("ko");
    expect(resolveLocale(null, "fr,en-US;q=0.8")).toBe("en");
    expect(resolveLocale(null, "ja,ko;q=0.5")).toBe("ko");
  });

  it("answers English where nothing names either", () => {
    expect(resolveLocale(null, null)).toBe("en");
    expect(resolveLocale(null, "fr,de;q=0.5")).toBe("en");
  });

  it("prefers the person's own choice to the browser's", () => {
    expect(resolveLocale("ko", "en-US")).toBe("ko");
    expect(resolveLocale("en", "ko-KR")).toBe("en");
  });

  it("ignores a choice that is not a language it speaks", () => {
    expect(resolveLocale("fr", "ko-KR")).toBe("ko");
  });
});
