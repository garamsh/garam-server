import { describe, expect, it } from "vitest";

import { pageBounds, parseCanvas, safeColor } from "@/lib/canvas";

const page = (name: string, ...elements: string[]) =>
  `# {"id":"${name}","name":"${name}"}\n${elements.join("\n")}\n`;

describe("parseCanvas", () => {
  it("reads pages and their elements", () => {
    const pages = parseCanvas(
      `garam-canvas 1\n${page("one", '{"id":"a","type":"rectangle","x":1,"y":2,"width":3,"height":4}')}`,
    );
    expect(pages).toHaveLength(1);
    expect(pages?.[0].name).toBe("one");
    expect(pages?.[0].elements[0]).toMatchObject({ id: "a", x: 1, width: 3 });
  });

  it("refuses text that is not a canvas", () => {
    expect(parseCanvas("# a note")).toBeUndefined();
    expect(parseCanvas("")).toBeUndefined();
  });
});

describe("safeColor", () => {
  it("keeps a colour and drops what could carry markup", () => {
    expect(safeColor("#aabbcc", "#000")).toBe("#aabbcc");
    expect(safeColor('red" onload="x', "#000")).toBe("#000");
    expect(safeColor(7, "#000")).toBe("#000");
  });
});

describe("pageBounds", () => {
  it("is a default box for an empty page", () => {
    const b = pageBounds({ id: "p", name: "p", elements: [] });
    expect(b.width).toBeGreaterThan(0);
    expect(b.height).toBeGreaterThan(0);
  });
});
