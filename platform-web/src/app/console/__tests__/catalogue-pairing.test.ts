import { describe, expect, it } from "vitest";

import { navigationEn } from "@/lib/messages/navigation.en";
import { navigationKo } from "@/lib/messages/navigation.ko";
import { shellEn } from "@/lib/messages/shell.en";
import { shellKo } from "@/lib/messages/shell.ko";

const slots = (text: string) => (text.match(/\{\w+\}/g) ?? []).sort();

describe.each([
  ["the shell", shellEn, shellKo],
  ["the palette", navigationEn, navigationKo],
])("the catalogue of %s", (_name, en, ko) => {
  it("has a Korean word, with the same slots, for every English one", () => {
    const korean: Record<string, string> = ko;
    for (const [key, english] of Object.entries(en)) {
      expect(korean[key], key).toBeTruthy();
      expect(slots(korean[key]), key).toEqual(slots(english));
    }
  });

  it("has no Korean word without an English one", () => {
    expect(Object.keys(ko).sort()).toEqual(Object.keys(en).sort());
  });
});
