import type { ExcalidrawElement } from "@excalidraw/excalidraw/element/types";
import { describe, expect, it } from "vitest";

import {
  MAX_CANVAS_PAGES,
  canvasProblem,
  canvasToEdit,
  encodeCanvas,
  newPage,
} from "@/lib/canvas-document";

const element = (fields: Record<string, unknown>) =>
  ({
    id: "e1",
    type: "rectangle",
    x: 0,
    y: 0,
    width: 10,
    height: 10,
    strokeColor: "#000000",
    backgroundColor: "transparent",
    strokeWidth: 1,
    opacity: 100,
    version: 1,
    isDeleted: false,
    ...fields,
  }) as unknown as ExcalidrawElement;

describe("a canvas body", () => {
  it("reads back every field it was written with, and leaves out what was deleted", () => {
    const kept = element({ roundness: { type: 3 }, seed: 42 });
    const body = encodeCanvas([
      {
        id: "p1",
        name: "Plan",
        elements: [kept, element({ id: "e2", isDeleted: true })],
      },
    ]);

    expect(body.split("\n")).toEqual([
      "garam-canvas 1",
      '# {"id":"p1","name":"Plan"}',
      JSON.stringify(kept),
    ]);
    expect(canvasToEdit(body)).toEqual([
      { id: "p1", name: "Plan", elements: [kept] },
    ]);
  });

  it("starts on one empty page where nothing is drawn yet", () => {
    const pages = canvasToEdit("");
    expect(pages).toHaveLength(1);
    expect(pages?.[0]).toMatchObject({ name: "Page 1", elements: [] });
  });

  it("is not edited where it does not read as a canvas", () => {
    expect(canvasToEdit("# A page")).toBeUndefined();
    expect(canvasToEdit("garam-canvas 1\n{}")).toBeUndefined();
    expect(
      canvasToEdit(
        'garam-canvas 1\n# {"id":"p1","name":"A"}\n{"id":"e1","type":"script"}',
      ),
    ).toBeUndefined();
    expect(
      canvasToEdit(
        'garam-canvas 1\n# {"id":"p1","name":"A"}\n# {"id":"p1","name":"B"}',
      ),
    ).toBeUndefined();
  });

  it("says why the platform would refuse it before it is saved", () => {
    const pages = Array.from({ length: MAX_CANVAS_PAGES + 1 }, (_, i) =>
      newPage(`Page ${i + 1}`),
    );
    expect(canvasProblem(pages)).toEqual({
      word: "cowork.canvas.problem.pages",
      values: { max: MAX_CANVAS_PAGES },
    });
    expect(
      canvasProblem([
        { id: "p1", name: "A", elements: [element({ strokeColor: "url(x)" })] },
      ]),
    ).toEqual({
      word: "cowork.canvas.problem.color",
      values: { color: "url(x)" },
    });
    expect(
      canvasProblem([{ id: "p1", name: "A", elements: [element({})] }]),
    ).toBeUndefined();
  });
});
