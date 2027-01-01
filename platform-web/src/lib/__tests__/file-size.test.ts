import { describe, expect, it } from "vitest";

import { sizeText } from "@/lib/file-size";
import { translator } from "@/lib/messages";

describe("sizeText", () => {
  it("words a size in the unit that reads shortest, in either language", () => {
    for (const locale of ["en", "ko"] as const) {
      const t = translator(locale);
      expect(sizeText(t, 512)).toContain("512");
      expect(sizeText(t, 2048)).toContain("2");
      expect(sizeText(t, 2048)).toContain("KiB");
      expect(sizeText(t, 5 * 1024 * 1024)).toContain("MiB");
      expect(sizeText(t, 3 * 1024 ** 3)).toBe("3.0 GiB");
    }
  });

  it("says bytes in Korean for a small file", () => {
    expect(sizeText(translator("ko"), 10)).toContain("바이트");
  });
});
