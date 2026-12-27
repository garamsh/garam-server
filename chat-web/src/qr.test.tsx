// @vitest-environment jsdom
import { cleanup, render, screen } from "@testing-library/react";
import jsQR from "jsqr";
import { afterEach, expect, test } from "vitest";

import { Qr } from "./qr";

afterEach(cleanup);

test("the code is drawn as shapes, black on white", () => {
  render(<Qr text={`RD1.${"A".repeat(108)}`} label="code" />);
  const drawn = screen.getByRole("img", { name: "code" });
  expect(drawn.getAttribute("class")).toContain("bg-white");
  const size = Number(drawn.getAttribute("viewBox")!.split(" ")[2]);
  // 112 characters need more than a small code holds.
  expect(size).toBeGreaterThanOrEqual(41);
  // The finder pattern's first row, seven dark squares.
  const path = drawn.querySelector("path")!.getAttribute("d")!;
  for (let x = 0; x < 7; x++) expect(path).toContain(`M${x} 0h1v1h-1z`);
});

test("a reader reads back the code that is drawn", () => {
  const text = `RD1.${"Ab9_-x".repeat(18)}`;
  render(<Qr text={text} label="code" />);
  const drawn = screen.getByRole("img", { name: "code" });
  const size = Number(drawn.getAttribute("viewBox")!.split(" ")[2]);
  const path = drawn.querySelector("path")!.getAttribute("d")!;
  // Each square four pixels wide, with the quiet border a reader needs.
  const scale = 4;
  const side = (size + 8) * scale;
  const pixels = new Uint8ClampedArray(side * side * 4).fill(255);
  for (const [, x, y] of path.matchAll(/M(\d+) (\d+)h1v1h-1z/g)) {
    for (let row = 0; row < scale; row++) {
      for (let column = 0; column < scale; column++) {
        const at =
          ((Number(y) + 4) * scale + row) * side +
          (Number(x) + 4) * scale +
          column;
        pixels.set([0, 0, 0], at * 4);
      }
    }
  }
  expect(jsQR(pixels, side, side)?.data).toBe(text);
});
