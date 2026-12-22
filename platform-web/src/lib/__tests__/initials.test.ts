import { describe, expect, it } from "vitest";

import { initials } from "@/lib/initials";

describe("initials", () => {
  it.each([
    ["이현우", "이"],
    ["한빛 스튜디오", "한"],
    ["田中 太郎", "田"],
    ["さくら", "さ"],
  ])("takes one character of %s, which two would not fit", (name, mark) => {
    expect(initials(name)).toBe(mark);
  });

  it.each([
    ["Rowan Kim", "RK"],
    ["sauce", "SA"],
    ["Ada Byron Lovelace", "AB"],
    ["", ""],
  ])("takes the letters of %s", (name, mark) => {
    expect(initials(name)).toBe(mark);
  });
});
