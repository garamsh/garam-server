// @vitest-environment jsdom
import { cleanup, render, screen } from "@testing-library/react";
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
